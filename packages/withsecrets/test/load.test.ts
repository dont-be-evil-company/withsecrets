import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";

import { generate } from "../src/generate.js";
import { withsecrets } from "../src/index.js";

let binary = "";
const previousCwd = process.cwd();
const previousBin = process.env.WITHSECRETS_BIN;

function repoRoot(): string {
  let dir = path.dirname(fileURLToPath(import.meta.url));
  for (;;) {
    if (existsSync(path.join(dir, "go.mod"))) return dir;
    const parent = path.dirname(dir);
    if (parent === dir) throw new Error("go.mod not found");
    dir = parent;
  }
}

before(() => {
  binary = path.join(tmpdir(), `withsecrets-ws-test-${process.pid}`);
  execFileSync("go", ["build", "-o", binary, "."], {
    cwd: repoRoot(),
    env: { ...process.env, CGO_ENABLED: "0" },
    stdio: "inherit",
  });
  process.env.WITHSECRETS_BIN = binary;
});

after(() => {
  process.chdir(previousCwd);
  if (previousBin === undefined) delete process.env.WITHSECRETS_BIN;
  else process.env.WITHSECRETS_BIN = previousBin;
});

void test("load deserializes values and copies strings onto process.env", () => {
  const dir = mkdtempSync(path.join(tmpdir(), "ws-load-"));
  writeFileSync(
    path.join(dir, "ws.yaml"),
    `default:
  provider: local
  env:
    WS_LOAD_PORT:
      value: "8080"
      type: int
      description: Listen port
    WS_LOAD_FLAG:
      value: "true"
      type: bool
    WS_LOAD_NAME:
      value: hello
    WS_LOAD_FLAGS:
      value: '{"beta":true}'
      type: json-object
prod:
  provider: local
  env:
    WS_LOAD_PORT:
      value: "9090"
      type: number
`,
  );

  const saved = {
    WS_LOAD_PORT: process.env.WS_LOAD_PORT,
    WS_LOAD_FLAG: process.env.WS_LOAD_FLAG,
    WS_LOAD_NAME: process.env.WS_LOAD_NAME,
    WS_LOAD_FLAGS: process.env.WS_LOAD_FLAGS,
  };
  process.chdir(dir);
  try {
    const ws = withsecrets.load();
    assert.equal(ws.process.env.WS_LOAD_PORT, 8080);
    assert.equal(ws.process.env.WS_LOAD_FLAG, true);
    assert.equal(ws.process.env.WS_LOAD_NAME, "hello");
    assert.deepEqual(ws.process.env.WS_LOAD_FLAGS, { beta: true });
    assert.equal(process.env.WS_LOAD_PORT, "8080");
    assert.equal(process.env.WS_LOAD_FLAG, "true");
    assert.equal(process.env.WS_LOAD_FLAGS, '{"beta":true}');

    const loadNamed = withsecrets.load as (env?: string) => {
      process: { env: Record<string, unknown> };
    };
    const prod = loadNamed("prod");
    assert.equal(prod.process.env.WS_LOAD_PORT, 9090);
    assert.equal(process.env.WS_LOAD_PORT, "9090");
  } finally {
    for (const [key, value] of Object.entries(saved)) {
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
  }
});

void test("load and generate merge parent configs with the child winning", () => {
  const root = mkdtempSync(path.join(tmpdir(), "ws-merge-"));
  const child = path.join(root, "app");
  mkdirSync(child);
  writeFileSync(
    path.join(root, "ws.yaml"),
    `default:
  provider: local
  env:
    WS_MERGE_PARENT:
      value: "1"
      type: int
    WS_MERGE_SHARED:
      value: "1"
      type: int
`,
  );
  writeFileSync(
    path.join(child, "ws.yaml"),
    `default:
  provider: local
  env:
    WS_MERGE_SHARED:
      value: "2"
      type: int
    WS_MERGE_CHILD:
      value: child
`,
  );

  const saved = {
    WS_MERGE_PARENT: process.env.WS_MERGE_PARENT,
    WS_MERGE_SHARED: process.env.WS_MERGE_SHARED,
    WS_MERGE_CHILD: process.env.WS_MERGE_CHILD,
  };
  const savedCwd = process.cwd();
  process.chdir(child);
  try {
    const ws = withsecrets.load();
    assert.equal(ws.process.env.WS_MERGE_PARENT, 1);
    assert.equal(ws.process.env.WS_MERGE_SHARED, 2);
    assert.equal(ws.process.env.WS_MERGE_CHILD, "child");

    const merged = readFileSync(generate({ cwd: child }), "utf8");
    assert.match(merged, /WS_MERGE_PARENT: number;/);
    assert.match(merged, /WS_MERGE_SHARED: number;/);
    assert.match(merged, /WS_MERGE_CHILD: string;/);

    const closest = readFileSync(generate({ cwd: child, configMergeUpwards: 0 }), "utf8");
    assert.doesNotMatch(closest, /WS_MERGE_PARENT/);
    assert.match(closest, /WS_MERGE_SHARED: number;/);
    assert.match(closest, /WS_MERGE_CHILD: string;/);
  } finally {
    process.chdir(savedCwd);
    for (const [key, value] of Object.entries(saved)) {
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
  }
});

void test("load and generate include a file inherited by a parent config", () => {
  const root = mkdtempSync(path.join(tmpdir(), "ws-file-inherit-"));
  const child = path.join(root, "app");
  const services = path.join(root, "services");
  mkdirSync(child);
  mkdirSync(services);
  writeFileSync(
    path.join(services, "ws.yaml"),
    `default:
  provider: local
  env:
    WS_INHERIT_DOWN:
      value: "9"
      type: int
    WS_INHERIT_ONLY:
      value: from-down
    WS_INHERIT_SHARED:
      value: "1"
      type: int
`,
  );
  writeFileSync(
    path.join(root, "ws.yaml"),
    `inherits:
  - ./services/ws.yaml
default:
  provider: local
  env:
    WS_INHERIT_DOWN:
      value: "1"
      type: int
    WS_INHERIT_SHARED:
      value: "1"
      type: int
`,
  );
  writeFileSync(
    path.join(child, "ws.yaml"),
    `default:
  provider: local
  env:
    WS_INHERIT_SHARED:
      value: "2"
      type: int
    WS_INHERIT_CHILD:
      value: child
`,
  );

  const keys = ["WS_INHERIT_DOWN", "WS_INHERIT_ONLY", "WS_INHERIT_SHARED", "WS_INHERIT_CHILD"] as const;
  const saved = Object.fromEntries(keys.map((key) => [key, process.env[key]]));
  const savedCwd = process.cwd();
  process.chdir(child);
  try {
    const ws = withsecrets.load();
    assert.equal(ws.process.env.WS_INHERIT_DOWN, 1);
    assert.equal(ws.process.env.WS_INHERIT_ONLY, "from-down");
    assert.equal(ws.process.env.WS_INHERIT_SHARED, 2);
    assert.equal(ws.process.env.WS_INHERIT_CHILD, "child");

    const merged = readFileSync(generate({ cwd: child }), "utf8");
    assert.match(merged, /WS_INHERIT_DOWN: number;/);
    assert.match(merged, /WS_INHERIT_ONLY: string;/);
    assert.match(merged, /WS_INHERIT_SHARED: number;/);
    assert.match(merged, /WS_INHERIT_CHILD: string;/);

    const closest = readFileSync(generate({ cwd: child, configMergeUpwards: 0 }), "utf8");
    assert.doesNotMatch(closest, /WS_INHERIT_DOWN/);
    assert.doesNotMatch(closest, /WS_INHERIT_ONLY/);
    assert.match(closest, /WS_INHERIT_SHARED: number;/);
    assert.match(closest, /WS_INHERIT_CHILD: string;/);
  } finally {
    process.chdir(savedCwd);
    for (const key of keys) {
      const value = saved[key];
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
  }
});

void test("generate writes declarations from ws schema", () => {
  const dir = mkdtempSync(path.join(tmpdir(), "ws-generate-"));
  writeFileSync(
    path.join(dir, "withsecrets.yaml"),
    `default:
  provider: local
  env:
    WS_LOAD_PORT:
      value: "8080"
      type: number
      description: Listen port
prod:
  provider: local
  inherits: default
  env:
    WS_LOAD_FLAGS:
      value: "{}"
      type: json-object
      description: Feature flags
`,
  );

  const out = generate({ cwd: dir });
  const text = readFileSync(out, "utf8");
  assert.equal(out, path.join(dir, "withsecrets-env.d.ts"));
  assert.match(text, /Listen port/);
  assert.match(text, /@withsecrets type int/);
  assert.match(text, /WS_LOAD_PORT: number;/);
  assert.match(text, /Feature flags/);
  assert.match(text, /WS_LOAD_FLAGS: Record<string, never>;/);
  assert.match(text, /prod:/);
  assert.match(text, /default:/);
  assert.doesNotMatch(text, /\[name: string\]/);
  assert.doesNotMatch(text, /8080/);
});

void test("generate infers nested json, stays deterministic, and keeps the previous file on failure", () => {
  const dir = mkdtempSync(path.join(tmpdir(), "ws-generate-nested-"));
  const secret = "super-secret-value";
  writeFileSync(
    path.join(dir, "ws.yaml"),
    `default:
  provider: local
  env:
    APP_CONFIG:
      value: '{"password":"${secret}","database":{"host":"db.internal","port":5432,"replicas":[{"host":"replica-host-secret","port":5432}]},"features":["search"],"empty":{}}'
      type: json-object
      description: Application config
    MIXED:
      value: '[1, "a", null]'
      type: json-array
prod:
  provider: local
  env:
    APP_CONFIG:
      value: '{"password":"${secret}","database":{"port":1,"host":"db.internal"},"features":["search"],"empty":{}}'
      type: json-object
`,
  );

  const out = generate({ cwd: dir });
  const first = readFileSync(out, "utf8");
  assert.doesNotMatch(first, new RegExp(secret));
  assert.doesNotMatch(first, /db\.internal/);
  assert.doesNotMatch(first, /replica-host-secret/);
  assert.match(first, /replicas: Array</);
  assert.match(first, /password: string;/);
  assert.match(first, /features: string\[\];/);
  assert.match(first, /empty: Record<string, never>;/);
  assert.match(first, /MIXED: \(number \| string \| null\)\[\];/);

  const second = readFileSync(generate({ cwd: dir }), "utf8");
  assert.equal(first, second);

  writeFileSync(
    path.join(dir, "ws.yaml"),
    `default:
  provider: local
  env:
    APP_CONFIG:
      value: 'not-json ${secret}'
      type: json-object
`,
  );
  assert.throws(
    () => generate({ cwd: dir }),
    (error: unknown) => {
      const message = error instanceof Error ? error.message : String(error);
      assert.match(message, /APP_CONFIG/);
      assert.doesNotMatch(message, new RegExp(secret));
      assert.doesNotMatch(message, /not-json/);
      return true;
    },
  );
  assert.equal(readFileSync(out, "utf8"), first);
  assert.doesNotMatch(readFileSync(out, "utf8"), new RegExp(secret));
});
