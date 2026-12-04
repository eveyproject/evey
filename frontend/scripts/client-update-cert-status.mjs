#!/usr/bin/env node
// How long the signing certificate of the app updates has left
// (docs/client-updates.md, "Keys").
//
//   node client-update-cert-status.mjs [--cert <file>] [--against <file>]
//
// The certificate is public, every signed manifest carries it, so the copy
// committed in client-updates/signing-certificate.pem is checked on every CI
// run, long before a release needs it: a warning from WARN_DAYS, a failure
// from MIN_REMAINING_DAYS, when a release would be refused anyway.
// --against <file> also requires another copy (the one the signing job
// holds) to be that same certificate: a renewal half done fails there.
// Exit 1 on a failure, 0 otherwise.
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import url from "node:url";
import { MIN_REMAINING_DAYS } from "./client-update-signing.mjs";

export const WARN_DAYS = 60;
const DAY_MS = 86_400_000;
const RENEW = "make client-update-cert-renew";

/** {level: "ok" | "warn" | "error", daysLeft, message} for a signing certificate. */
export function certStatus({ leafPem, rootPem, now = Date.now() }) {
  let leaf;
  let root;
  try {
    leaf = new crypto.X509Certificate(leafPem);
    root = new crypto.X509Certificate(rootPem);
  } catch {
    return { level: "error", daysLeft: 0, message: "the signing certificate or the root is not a certificate" };
  }
  if (!leaf.checkIssued(root) || !leaf.verify(root.publicKey)) {
    return { level: "error", daysLeft: 0, message: "the signing certificate was not issued by client-updates/certificate.pem" };
  }
  const to = Date.parse(leaf.validTo);
  const daysLeft = Math.floor((to - now) / DAY_MS);
  const until = new Date(to).toISOString().slice(0, 10);
  if (daysLeft < MIN_REMAINING_DAYS) {
    return { level: "error", daysLeft, message: `the signing certificate expires on ${until} (${daysLeft} days): releases are refused from ${MIN_REMAINING_DAYS} days, run ${RENEW}` };
  }
  if (daysLeft < WARN_DAYS) {
    return { level: "warn", daysLeft, message: `the signing certificate expires on ${until} (${daysLeft} days): run ${RENEW}` };
  }
  return { level: "ok", daysLeft, message: `the signing certificate is valid until ${until} (${daysLeft} days)` };
}

/** Whether two PEM files hold the same certificate. */
export function sameCertificate(aPem, bPem) {
  try {
    return new crypto.X509Certificate(aPem).fingerprint256 === new crypto.X509Certificate(bPem).fingerprint256;
  } catch {
    return false;
  }
}

function main(argv) {
  const here = path.dirname(url.fileURLToPath(import.meta.url));
  const args = {};
  for (let i = 0; i < argv.length; i += 2) args[argv[i].replace(/^--/, "")] = argv[i + 1];
  const certFile = args.cert ?? path.join(here, "../client-updates/signing-certificate.pem");
  const rootFile = path.join(here, "../client-updates/certificate.pem");
  const ci = process.env.GITHUB_ACTIONS === "true";
  const report = (level, message) => {
    if (ci && level !== "ok") console.log(`::${level === "warn" ? "warning" : "error"}::${message}`);
    else console.log(`client updates: ${message}`);
  };

  const leafPem = fs.readFileSync(certFile, "utf8");
  const status = certStatus({ leafPem, rootPem: fs.readFileSync(rootFile, "utf8") });
  report(status.level, status.message);
  let failed = status.level === "error";
  if (args.against !== undefined && !sameCertificate(leafPem, fs.readFileSync(args.against, "utf8"))) {
    report("error", `${args.against} is not client-updates/signing-certificate.pem: finish the renewal (${RENEW}) or commit the new certificate`);
    failed = true;
  }
  return failed ? 1 : 0;
}

if (process.argv[1] && path.resolve(process.argv[1]) === url.fileURLToPath(import.meta.url)) {
  process.exit(main(process.argv.slice(2)));
}
