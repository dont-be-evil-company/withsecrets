import assert from "node:assert/strict";
import { test } from "node:test";

import { deserializeValue } from "../src/deserialize.js";

void test("string types stay strings", () => {
  assert.equal(deserializeValue("NAME", "hello", undefined), "hello");
  assert.equal(deserializeValue("NAME", "hello", "string"), "hello");
  assert.equal(deserializeValue("NAME", "hello", "str"), "hello");
});

void test("bool int and float parse", () => {
  assert.equal(deserializeValue("FLAG", "TRUE", "boolean"), true);
  assert.equal(deserializeValue("FLAG", "0", "bool"), false);
  assert.equal(deserializeValue("PORT", "8080", "number"), 8080);
  assert.equal(deserializeValue("PORT", "-12", "int"), -12);
  assert.equal(deserializeValue("RATIO", "1.5", "float"), 1.5);
  assert.equal(deserializeValue("RATIO", "1e2", "float"), 100);
});

void test("structured types parse", () => {
  assert.deepEqual(deserializeValue("FLAGS", '{"beta":true}', "json-object"), { beta: true });
  assert.deepEqual(deserializeValue("LIST", "[1,2]", "json-array"), [1, 2]);
  assert.deepEqual(deserializeValue("DOC", "beta: true\n", "yaml"), { beta: true });
  assert.deepEqual(deserializeValue("DOC", 'title = "hi"\n', "toml"), { title: "hi" });
  assert.deepEqual(deserializeValue("DOC", "[db]\nhost=localhost\n", "ini"), {
    db: { host: "localhost" },
  });
});

void test("invalid values name the variable", () => {
  assert.throws(() => deserializeValue("FLAG", "yes", "bool"), /FLAG/);
  assert.throws(() => deserializeValue("PORT", "1.5", "int"), /PORT/);
  assert.throws(() => deserializeValue("FLAGS", "[]", "json-object"), /FLAGS/);
  assert.throws(() => deserializeValue("LIST", "{}", "json-array"), /LIST/);
  assert.throws(() => deserializeValue("DOC", "{", "yaml"), /DOC/);
  assert.throws(() => deserializeValue("NAME", "x", "date"), /unknown type/);
});
