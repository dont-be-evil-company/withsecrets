#!/usr/bin/env node
import { generate } from "./generate.js";

const [command, ...args] = process.argv.slice(2);

if (command !== "generate") {
  usage();
}

let config: string | undefined;
let out: string | undefined;
for (let i = 0; i < args.length; i++) {
  const arg = args[i];
  if (arg === "--config") {
    config = args[++i];
    if (!config) usage();
  } else if (arg === "--out") {
    out = args[++i];
    if (!out) usage();
  } else if (arg === "--help" || arg === "-h") {
    console.log("usage: withsecrets generate [--config file] [--out file]");
    process.exit(0);
  } else {
    console.error(`unknown argument ${arg ?? ""}`);
    usage();
  }
}

try {
  console.log(generate({ config, out }));
} catch (error) {
  console.error(error instanceof Error ? error.message : String(error));
  process.exit(1);
}

function usage(): never {
  console.error("usage: withsecrets generate [--config file] [--out file]");
  process.exit(1);
}
