import { fofaSettingsForm } from "./fofa-settings.ts";

import assert from "node:assert/strict";
import test from "node:test";

test("saves a complete pair when nothing is stored yet", () => {
  const form = fofaSettingsForm({ fofa_source: "none" }, " analyst@example.test ", " fofa-key ");
  assert.equal(form.canSave, true);
  assert.equal(form.canTest, true);
  assert.equal(form.canClear, false);
  assert.equal(form.source, "none");
  assert.deepEqual(form.patch, { fofa_email: "analyst@example.test", fofa_api_key: "fofa-key" });
});

test("refuses to save half a pair without a stored counterpart", () => {
  assert.equal(fofaSettingsForm({ fofa_source: "none" }, "analyst@example.test", "").canSave, false);
  assert.equal(fofaSettingsForm({ fofa_source: "none" }, "", "fofa-key").canSave, false);
  assert.equal(fofaSettingsForm({ fofa_source: "none" }, "   ", "\t").canSave, false);
  assert.equal(fofaSettingsForm({ fofa_source: "none" }, "analyst@example.test", "").canTest, false);
});

test("empty inputs keep a saved pair and only send changed fields", () => {
  const settings = {
    fofa_email_set: true,
    fofa_key_set: true,
    fofa_source: "settings",
  };
  const untouched = fofaSettingsForm(settings, "", "");
  assert.equal(untouched.canSave, false);
  assert.equal(untouched.canTest, true);
  assert.equal(untouched.canClear, true);
  assert.equal(untouched.source, "settings");
  assert.deepEqual(untouched.patch, {});

  const rotatedKey = fofaSettingsForm(settings, "", " new-key ");
  assert.equal(rotatedKey.canSave, true);
  assert.equal(rotatedKey.canTest, true);
  assert.deepEqual(rotatedKey.patch, { fofa_api_key: "new-key" });
});

test("a stored email can be completed by entering only a key", () => {
  const form = fofaSettingsForm({ fofa_email_set: true, fofa_key_set: false, fofa_source: "none" }, "", "key");
  assert.equal(form.canSave, true);
  assert.equal(form.canTest, true);
  assert.deepEqual(form.patch, { fofa_api_key: "key" });
});

test("environment credentials are reported but are not clearable", () => {
  const form = fofaSettingsForm({ fofa_email_set: false, fofa_key_set: false, fofa_source: "environment" }, "", "");
  assert.equal(form.source, "environment");
  assert.equal(form.canSave, false);
  assert.equal(form.canTest, true);
  assert.equal(form.canClear, false);
});

test("missing settings disable both actions", () => {
  const form = fofaSettingsForm(undefined, "analyst@example.test", "key");
  assert.equal(form.canSave, false);
  assert.equal(form.canTest, false);
  assert.equal(form.canClear, false);
  assert.equal(form.source, "none");
});

test("offers a credential test for complete inputs or a configured source", () => {
  const unconfigured = { fofa_source: "none" };
  assert.equal(fofaSettingsForm(unconfigured, "", "").canTest, false);
  assert.equal(fofaSettingsForm(unconfigured, "only@example.test", "").canTest, false);
  assert.equal(fofaSettingsForm(unconfigured, "analyst@example.test", "key").canTest, true);
  assert.equal(fofaSettingsForm({ fofa_source: "settings" }, "", "").canTest, true);
  assert.equal(fofaSettingsForm({ fofa_source: "environment" }, "", "").canTest, true);
  assert.equal(fofaSettingsForm({ fofa_source: "environment" }, "only@example.test", "").canTest, false);
});
