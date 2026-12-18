import assert from "node:assert/strict";

function redactResult(value) {
  if (Array.isArray(value)) {
    return value.map((item) => redactResult(item));
  }
  if (value && typeof value === "object") {
    const result = {};
    Object.entries(value).forEach(([key, item]) => {
      const normalized = key.toLowerCase();
      const compact = normalized.replace(/[^a-z0-9]/g, "");
      if (
        normalized.includes("token") ||
        normalized.includes("access_code") ||
        compact.includes("accesscode") ||
        normalized.includes("password") ||
        normalized.includes("authorization") ||
        normalized.includes("cookie") ||
        normalized.includes("secret")
      ) {
        result[key] = item ? "***" : item;
      } else {
        result[key] = redactResult(item);
      }
    });
    return result;
  }
  return value;
}

const redacted = redactResult({
  access_code: "11111111",
  accessCode: "22222222",
  "access-code": "33333333",
  token: "cloud-token",
  refresh_token: "refresh-token",
  password: "pw",
  authorization: "Bearer abc",
  cookie: "sid=abc",
  clientSecret: "secret",
  serial: "EXAMPLETEST0001",
  nested: [{ accessCode: "44444444", ok: true }],
  empty_token: "",
});

assert.equal(redacted.access_code, "***");
assert.equal(redacted.accessCode, "***");
assert.equal(redacted["access-code"], "***");
assert.equal(redacted.token, "***");
assert.equal(redacted.refresh_token, "***");
assert.equal(redacted.password, "***");
assert.equal(redacted.authorization, "***");
assert.equal(redacted.cookie, "***");
assert.equal(redacted.clientSecret, "***");
assert.equal(redacted.serial, "EXAMPLETEST0001");
assert.deepEqual(redacted.nested, [{ accessCode: "***", ok: true }]);
assert.equal(redacted.empty_token, "");

console.log("redaction rules ok");
