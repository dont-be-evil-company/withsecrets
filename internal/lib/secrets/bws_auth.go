package secrets

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const (
	bwsAccessTokenEnv = "BWS_ACCESS_TOKEN"
	bwsConfigFileEnv  = "BWS_CONFIG_FILE"
	bwsProfileEnv     = "BWS_PROFILE"
	bwsServerURLEnv   = "BWS_SERVER_URL"
)

// accessTokenIDPattern matches the UUID embedded in a Secrets Manager access token.
var accessTokenIDPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// bwsCredentials is the login material the bws CLI would pass to the Secrets Manager SDK.
type bwsCredentials struct {
	accessToken string
	apiURL      *string
	identityURL *string
	stateFile   *string
}

type bwsConfig struct {
	Profiles map[string]bwsProfile `toml:"profiles"`
}

type bwsProfile struct {
	ServerBase     string `toml:"server_base"`
	ServerAPI      string `toml:"server_api"`
	ServerIdentity string `toml:"server_identity"`
	StateDir       string `toml:"state_dir"`
	// StateOptOut is a string ("true", "1"), a boolean, or an integer in bws config files.
	StateOptOut any `toml:"state_opt_out"`
}

func (p *bwsProfile) stateOptOut() bool {
	if p == nil || p.StateOptOut == nil {
		return false
	}
	switch v := p.StateOptOut.(type) {
	case bool:
		return v
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true":
			return true
		default:
			return false
		}
	case int64:
		return v != 0
	case uint64:
		return v != 0
	default:
		return false
	}
}

// loadBWSCredentials reads the access token, server, and state file that bws uses.
// A missing config file means Bitwarden Cloud. BWS_SERVER_URL replaces the profile server.
func loadBWSCredentials() (*bwsCredentials, error) {
	accessToken := strings.TrimSpace(os.Getenv(bwsAccessTokenEnv))
	if accessToken == "" {
		return nil, fmt.Errorf("Bitwarden access token is required (set env BWS_ACCESS_TOKEN)")
	}
	tokenID, err := parseBWSAccessTokenID(accessToken)
	if err != nil {
		return nil, err
	}

	profile, err := selectBWSProfile(tokenID)
	if err != nil {
		return nil, err
	}

	apiURL, identityURL := profileServerURLs(profile)
	stateFile, err := bwsStateFile(profile, tokenID)
	if err != nil {
		return nil, err
	}

	return &bwsCredentials{
		accessToken: accessToken,
		apiURL:      apiURL,
		identityURL: identityURL,
		stateFile:   stateFile,
	}, nil
}

// parseBWSAccessTokenID returns the access-token id from 0.<uuid>.<secret>:<key>.
func parseBWSAccessTokenID(token string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("invalid BWS_ACCESS_TOKEN: expected version.uuid.secret:key")
	}
	if _, err := strconv.Atoi(parts[0]); err != nil || parts[0] == "" {
		return "", fmt.Errorf("invalid BWS_ACCESS_TOKEN: expected version.uuid.secret:key")
	}
	if !accessTokenIDPattern.MatchString(parts[1]) {
		return "", fmt.Errorf("invalid BWS_ACCESS_TOKEN: expected version.uuid.secret:key")
	}
	secret, key, ok := strings.Cut(parts[2], ":")
	if !ok || secret == "" || key == "" {
		return "", fmt.Errorf("invalid BWS_ACCESS_TOKEN: expected version.uuid.secret:key")
	}
	return parts[1], nil
}

// selectBWSProfile follows bws: BWS_SERVER_URL wins, otherwise BWS_PROFILE, the token id, then default.
func selectBWSProfile(tokenID string) (*bwsProfile, error) {
	if serverURL := strings.TrimRight(strings.TrimSpace(os.Getenv(bwsServerURLEnv)), "/"); serverURL != "" {
		if !strings.HasPrefix(serverURL, "http://") && !strings.HasPrefix(serverURL, "https://") {
			return nil, fmt.Errorf("BWS_SERVER_URL must start with http:// or https://")
		}
		return &bwsProfile{ServerBase: serverURL}, nil
	}

	config, err := loadBWSConfig()
	if err != nil {
		return nil, err
	}

	profileName := strings.TrimSpace(os.Getenv(bwsProfileEnv))
	explicit := profileName != ""
	if !explicit {
		profileName = tokenID
	}
	if profile, ok := config.Profiles[profileName]; ok {
		selected := profile
		return &selected, nil
	}
	if explicit {
		return nil, fmt.Errorf("Bitwarden profile %q does not exist", profileName)
	}
	if profile, ok := config.Profiles["default"]; ok {
		selected := profile
		return &selected, nil
	}
	return nil, nil
}

func loadBWSConfig() (bwsConfig, error) {
	path, explicit, err := bwsConfigPath()
	if err != nil {
		return bwsConfig{}, err
	}
	buf, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) && !explicit {
			return bwsConfig{}, nil
		}
		if os.IsNotExist(err) {
			return bwsConfig{}, fmt.Errorf("Bitwarden config file does not exist: %s", path)
		}
		return bwsConfig{}, fmt.Errorf("failed to read Bitwarden config %s: %w", path, err)
	}

	var config bwsConfig
	if err := toml.Unmarshal(buf, &config); err != nil {
		return bwsConfig{}, fmt.Errorf("failed to parse Bitwarden config %s: %w", path, err)
	}
	return config, nil
}

// bwsConfigPath returns BWS_CONFIG_FILE or $HOME/.config/bws/config.
// The boolean is true when the path came from BWS_CONFIG_FILE.
func bwsConfigPath() (string, bool, error) {
	if path := strings.TrimSpace(os.Getenv(bwsConfigFileEnv)); path != "" {
		return path, true, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false, fmt.Errorf("home directory is required to locate the bws config: %w", err)
	}
	return filepath.Join(home, ".config", "bws", "config"), false, nil
}

// profileServerURLs returns nil URLs when the profile does not set a server, so the SDK uses Bitwarden Cloud.
func profileServerURLs(profile *bwsProfile) (*string, *string) {
	if profile == nil {
		return nil, nil
	}
	return serverEndpoint(profile.ServerAPI, profile.ServerBase, "/api"),
		serverEndpoint(profile.ServerIdentity, profile.ServerBase, "/identity")
}

func serverEndpoint(explicit, base, suffix string) *string {
	explicit = strings.TrimRight(strings.TrimSpace(explicit), "/")
	if explicit != "" {
		return &explicit
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil
	}
	endpoint := base + suffix
	return &endpoint
}

// bwsStateFile is {state_dir}/{access_token_id}, or nil when the profile opts out.
// state_dir defaults to $HOME/.config/bws/state. The directory is created so the SDK can write it.
func bwsStateFile(profile *bwsProfile, tokenID string) (*string, error) {
	if profile.stateOptOut() {
		return nil, nil
	}

	dir := ""
	if profile != nil {
		dir = strings.TrimSpace(profile.StateDir)
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("home directory is required to locate the bws state directory: %w", err)
		}
		dir = filepath.Join(home, ".config", "bws", "state")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create Bitwarden state directory: %w", err)
	}
	path := filepath.Join(dir, tokenID)
	return &path, nil
}
