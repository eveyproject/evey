// node --test frontend/scripts/client-update-cert-status.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { certStatus, sameCertificate, WARN_DAYS } from "./client-update-cert-status.mjs";

const DAY_MS = 86_400_000;
const dir = fs.mkdtempSync(path.join(os.tmpdir(), "cert-status-"));
const ssl = (...args) => execFileSync("openssl", args, { cwd: dir, stdio: "pipe" });

function root(name) {
  ssl("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", `${name}-key.pem`, "-out", `${name}.pem`, "-days", "3650",
    "-subj", `/CN=${name}`, "-addext", "basicConstraints=critical,CA:TRUE", "-addext", "keyUsage=critical,keyCertSign");
  return fs.readFileSync(path.join(dir, `${name}.pem`), "utf8");
}

function leaf(name, rootName, days) {
  ssl("req", "-newkey", "rsa:2048", "-nodes", "-keyout", `${name}-key.pem`, "-out", `${name}.csr`, "-subj", `/CN=${name}`);
  fs.writeFileSync(path.join(dir, `${name}.ext`), "basicConstraints=critical,CA:FALSE\nextendedKeyUsage=critical,codeSigning\n");
  ssl("x509", "-req", "-in", `${name}.csr`, "-CA", `${rootName}.pem`, "-CAkey", `${rootName}-key.pem`, "-CAcreateserial",
    "-days", String(days), "-extfile", `${name}.ext`, "-out", `${name}.pem`);
  return fs.readFileSync(path.join(dir, `${name}.pem`), "utf8");
}

const rootPem = root("root");
const otherRootPem = root("other");
const year = leaf("year", "root", 365);
const soon = leaf("soon", "root", 45);
const late = leaf("late", "root", 10);
const stranger = leaf("stranger", "other", 365);
void otherRootPem;

test("a certificate a year away is fine", () => {
  const s = certStatus({ leafPem: year, rootPem });
  assert.equal(s.level, "ok");
  assert.ok(s.daysLeft >= 363);
});

test("warns inside the warning window, before releases are refused", () => {
  const s = certStatus({ leafPem: soon, rootPem });
  assert.equal(s.level, "warn");
  assert.ok(s.daysLeft < WARN_DAYS);
  assert.match(s.message, /make client-update-cert-renew/);
});

test("fails once releases would be refused", () => {
  assert.equal(certStatus({ leafPem: late, rootPem }).level, "error");
  assert.equal(certStatus({ leafPem: year, rootPem, now: Date.now() + 400 * DAY_MS }).level, "error");
});

test("fails on a certificate another root issued", () => {
  const s = certStatus({ leafPem: stranger, rootPem });
  assert.equal(s.level, "error");
  assert.match(s.message, /not issued by/);
});

test("tells two copies of one certificate from two certificates", () => {
  assert.equal(sameCertificate(year, `${year}\n`), true);
  assert.equal(sameCertificate(year, soon), false);
  assert.equal(sameCertificate(year, "not a certificate"), false);
});

test.after(() => fs.rmSync(dir, { recursive: true, force: true }));
