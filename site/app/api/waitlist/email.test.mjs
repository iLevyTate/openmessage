import assert from "node:assert/strict";
import test from "node:test";
import { isValidEmail } from "./email.mjs";

test("waitlist accepts ordinary addresses and rejects malformed or oversized values", () => {
  assert.ok(isValidEmail("test+one@sample.example.org"));
  for (const email of ["", "@example.org", "a@x", "a@@x.y", "a @x.y", "a@.x", "a@x.", "a@x..y", "a@x" + ".x".repeat(5000)]) {
    assert.equal(isValidEmail(email), false);
  }
});
