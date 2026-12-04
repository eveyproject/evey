#!/usr/bin/env bash
# Renews the signing certificate of the app updates (docs/client-updates.md,
# "Keys"), on the machine that holds the root key. The root never leaves it.
#
#   client-update-cert-renew.sh <dir> [days]
#
# <dir> holds root-key.pem and the current leaf-key.pem / leaf-cert.pem. The
# current pair moves to <dir>/retired/leaf-<expiry>/, a new one is issued by
# the root, its certificate is copied to client-updates/signing-certificate.pem
# (public, to commit), and the two secrets of the GitHub environment
# client-update-signing are replaced through gh. Without gh, the commands to
# run are printed instead.
#
# Refuses while the current certificate has more than 60 days left, unless
# EVEY_CLIENT_UPDATE_RENEW_FORCE=1.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
dir="${1:-}"
days="${2:-365}"
[ -n "${dir}" ] || { echo "usage: $0 <dir> [days]" >&2; exit 2; }
[ -f "${dir}/root-key.pem" ] || { echo "${dir}/root-key.pem not found: renew on the machine that holds the root key" >&2; exit 1; }
public="${here}/../client-updates/signing-certificate.pem"
environment="client-update-signing"

if [ -f "${dir}/leaf-cert.pem" ]; then
  if [ "${EVEY_CLIENT_UPDATE_RENEW_FORCE:-}" != "1" ] && openssl x509 -in "${dir}/leaf-cert.pem" -noout -checkend $((60 * 86400)) >/dev/null; then
    echo "the current signing certificate has more than 60 days left ($(openssl x509 -in "${dir}/leaf-cert.pem" -noout -enddate | cut -d= -f2)); EVEY_CLIENT_UPDATE_RENEW_FORCE=1 to renew anyway" >&2
    exit 1
  fi
  expiry="$(date -u -d "$(openssl x509 -in "${dir}/leaf-cert.pem" -noout -enddate | cut -d= -f2)" +%Y%m%d)"
  retired="${dir}/retired/leaf-${expiry}"
  mkdir -p "${retired}"
  chmod 700 "${dir}/retired" "${retired}"
  mv "${dir}/leaf-key.pem" "${dir}/leaf-cert.pem" "${retired}/"
  echo "previous signing pair kept in ${retired}"
fi

"${here}/client-update-certificate.sh" leaf "${dir}" "${days}"
cp "${dir}/leaf-cert.pem" "${public}"
node "${here}/client-update-cert-status.mjs" --against "${dir}/leaf-cert.pem"

if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
  gh secret set EVEY_CLIENT_UPDATE_SIGNING_KEY --env "${environment}" < "${dir}/leaf-key.pem"
  gh secret set EVEY_CLIENT_UPDATE_SIGNING_CERT --env "${environment}" < "${dir}/leaf-cert.pem"
  echo "secrets of the ${environment} environment replaced"
else
  echo "gh is not available or not logged in; replace the two secrets yourself:"
  echo "  gh secret set EVEY_CLIENT_UPDATE_SIGNING_KEY --env ${environment} < ${dir}/leaf-key.pem"
  echo "  gh secret set EVEY_CLIENT_UPDATE_SIGNING_CERT --env ${environment} < ${dir}/leaf-cert.pem"
fi
echo "commit frontend/client-updates/signing-certificate.pem: the signing job refuses a key whose certificate is not that one"
