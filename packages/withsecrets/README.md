# @dont-be-evil-company/withsecrets

Typed replacement for dotenv.
Installing the package downloads the `ws` binary that matches this version into
`node_modules/@dont-be-evil-company/withsecrets/bin`.

`load` asks that binary for the environment and deserializes values whose `type` is not `string`.

```ts
import { withsecrets } from "@dont-be-evil-company/withsecrets";

const ws = withsecrets.load("prod"); // or withsecrets.load() for "default"
console.log(ws.process.env.PORT);
```

`ws.process.env` holds the deserialized values.

Node's `process.env` receives the original strings,
so other libraries and child processes still see them.

## Types

`withsecrets generate` resolves every environment in `ws.yaml` or `withsecrets.yaml` and
writes `withsecrets-env.d.ts` next to the config.

It merges parent configs up to the filesystem root. The closest file wins each
variable. A top-level `inherits` list in `ws.yaml` names other config files to
merge first, including a file in a subdirectory. `--config-merge-upwards` with no value means infinity. `--config-merge-upwards 0` keeps only the closest file and still follows that file's own `inherits` list. `load` uses
the same default, and accepts `{ configMergeUpwards }` when the two should match
a smaller walk.

Include that file in your TypeScript project.

Environment names autocomplete on `load`.

Each variable's description, declared type, and nested shape show up on `ws.process.env`.

```sh
withsecrets generate
# withsecrets generate --config ./ws.yaml --out ./src/env.d.ts
# withsecrets generate --config-merge-upwards 0
```

Generation contacts the configured secret providers.
A new secret, or a change to a JSON object's fields,
is invisible to TypeScript until you generate again.

The declarations are a snapshot of the structure that was resolved,
not a runtime validator.

If a provider or a declared type cannot be resolved, generation fails and
leaves an existing declaration file in place.

JSON objects and arrays are fully typed,
including nested properties and unions for arrays whose elements differ.

An empty array is `unknown[]`. An empty object is `Record<string, never>`.

Wildcard and path mappings become one typed variable per resolved name,
not an index signature.

The file does not contain secret values.

> [!CAUTION]
> It does contain environment names, variable names, and object property names,
> and those names can be sensitive.
> Review it before committing or sharing it.

YAML uses the YAML 1.2 core schema.

TOML dates and times are `unknown` because `load` returns `Date` values.
A TOML integer outside JavaScript's safe integer range fails generation.

INI follows the `ini` package.

A `prepare` or `postinstall` script in your app is a good place to run it.

The package's own install step only downloads the binary.

The binary has to be new enough to print the structural schema;
an older `ws` fails generation with a message to update it.

## Platforms

linux x64, darwin x64, darwin arm64, and win32 x64.
The download is checked against `SHA256SUMS` from the matching GitHub release.

`WITHSECRETS_BIN` points at a local `ws` binary.
`WS_SKIP_BINARY_DOWNLOAD=1` skips the download.
Version `0.0.0` and prerelease versions skip it too,
so a checkout of this repo can install without a published release.
