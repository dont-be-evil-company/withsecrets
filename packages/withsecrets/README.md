# @dont-be-evil-company/withsecrets

Typed replacement for dotenv. Installing the package downloads the `ws` binary that matches this version into `node_modules/@dont-be-evil-company/withsecrets/bin`. `load` asks that binary for the environment and deserializes values whose `type` is not `string`.

```ts
import { withsecrets } from "@dont-be-evil-company/withsecrets";

const ws = withsecrets.load("prod"); // or withsecrets.load() for "default"
console.log(ws.process.env.PORT);
```

`ws.process.env` holds the deserialized values. Node's `process.env` receives the original strings, so other libraries and child processes still see them.

## Types

`withsecrets generate` reads `ws.yaml` or `withsecrets.yaml` and writes `withsecrets-env.d.ts` next to it. Include that file in your TypeScript project. Environment names autocomplete on `load`, and each variable's description and type show up on `ws.process.env`.

```sh
withsecrets generate
# withsecrets generate --config ./ws.yaml --out ./withsecrets-env.d.ts
```

A `prepare` or `postinstall` script in your app is a good place to run it. The package's own install step only downloads the binary.

## Platforms

linux x64, darwin x64, darwin arm64, and win32 x64. The download is checked against `SHA256SUMS` from the matching GitHub release.

`WITHSECRETS_BIN` points at a local `ws` binary. `WS_SKIP_BINARY_DOWNLOAD=1` skips the download. Version `0.0.0` and prerelease versions skip it too, so a checkout of this repo can install without a published release.
