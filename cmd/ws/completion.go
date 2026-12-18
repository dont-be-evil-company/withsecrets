package ws

import (
	"sort"
	"strings"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/secrets"
	"github.com/spf13/cobra"
)

func registerEnvFlagCompletion(cmd *cobra.Command) {
	if err := cmd.RegisterFlagCompletionFunc("env", completeEnvironments); err != nil {
		panic(err)
	}
}

func completeEnvironments(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	files, err := completionProjectFiles(cmd, args)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names, err := secrets.EnvironmentNames(files)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return filterPrefix(names, toComplete), cobra.ShellCompDirectiveNoFileComp
}

func completeShowVariables(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	positional := completionPositionalArgs(cmd, args)
	if completionShowListingEnvironments(cmd, positional) {
		return completeEnvironments(cmd, args, toComplete)
	}

	files, err := completionProjectFiles(cmd, args)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	envs, err := secrets.ContributingEnvironments(files, completionShowEnvironment(cmd, positional))
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	seen := make(map[string]struct{})
	for _, env := range envs {
		for name := range env.Env {
			if name == "" || name == "*" {
				continue
			}
			seen[name] = struct{}{}
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return filterPrefix(names, toComplete), cobra.ShellCompDirectiveNoFileComp
}

func completionProjectFiles(cmd *cobra.Command, args []string) ([]string, error) {
	limit, err := config.ParseMergeUpwards(completionMergeUpwards(cmd, args))
	if err != nil {
		return nil, err
	}
	files, err := config.FindConfigFiles(completionConfigPath(cmd), limit)
	if err != nil {
		return nil, err
	}
	return config.ExpandInheritedConfigs(files)
}

// completionPositionalArgs drops a bare --config-merge-upwards limit.
// That flag uses NoOptDefVal, so Cobra leaves the following token in args.
func completionPositionalArgs(cmd *cobra.Command, args []string) []string {
	flag := cmd.Flag("config-merge-upwards")
	if flag == nil || !flag.Changed {
		return args
	}
	raw := flag.Value.String()
	if raw != "" && raw != "infinity" {
		return args
	}
	out := make([]string, 0, len(args))
	skipped := false
	for _, arg := range args {
		if !skipped && mergeUpwardsToken(arg) {
			skipped = true
			continue
		}
		out = append(out, arg)
	}
	return out
}

func completionMergeUpwards(cmd *cobra.Command, args []string) string {
	raw := completionFlagValue(cmd, "config-merge-upwards")
	flag := cmd.Flag("config-merge-upwards")
	if flag != nil && flag.Changed && (raw == "" || raw == "infinity") {
		for _, arg := range args {
			if mergeUpwardsToken(arg) {
				return arg
			}
		}
	}
	if raw == "" {
		return "infinity"
	}
	return raw
}

func completionConfigPath(cmd *cobra.Command) string {
	if path := completionFlagValue(cmd, "config"); path != "" {
		return path
	}
	return completionFlagValue(cmd, "path")
}

func completionShowListingEnvironments(cmd *cobra.Command, args []string) bool {
	return completionFlagValue(cmd, "env") == showListEnvironmentsValue && len(args) == 0
}

func completionShowEnvironment(cmd *cobra.Command, args []string) string {
	envName := completionFlagValue(cmd, "env")
	// show --env uses NoOptDefVal, so `--env staging` leaves staging in args.
	if envName == showListEnvironmentsValue && len(args) > 0 && args[0] != "" {
		return args[0]
	}
	if envName == "" || envName == showListEnvironmentsValue {
		return "default"
	}
	return envName
}

func completionFlagValue(cmd *cobra.Command, name string) string {
	if cmd == nil {
		return ""
	}
	flag := cmd.Flag(name)
	if flag == nil {
		return ""
	}
	return flag.Value.String()
}

func filterPrefix(names []string, prefix string) []string {
	if prefix == "" {
		return names
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		if strings.HasPrefix(name, prefix) {
			out = append(out, name)
		}
	}
	return out
}
