#!/usr/bin/env bash
# Real S3 programs against the gate, started by TestITClients. TOOLS is a folder that keeps them between runs.
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tools="${TOOLS:?a folder for the programs}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
bad=0
ok() {
  local name="$1"
  shift
  if "$@" >"$work/said" 2>&1; then echo "ok   $name"; else
    bad=$((bad + 1))
    echo "FAIL $name"
    tail -n 12 "$work/said"
  fi
}
no() {
  local name="$1"
  shift
  if "$@" >"$work/said" 2>&1; then
    bad=$((bad + 1))
    echo "FAIL $name was let through"
  else echo "ok   $name is refused"; fi
}
mkdir -p "$tools"
if [ ! -x "$tools/venv/bin/aws" ]; then
  mkdir -p "$tools/pip" && curl -fsSL -o "$tools/pip/pip.pyz" https://bootstrap.pypa.io/pip/pip.pyz &&
    python3 -m venv --clear --without-pip "$tools/venv" && "$tools/venv/bin/python3" "$tools/pip/pip.pyz" install -q boto3 awscrt awscli s3cmd
fi
if [ ! -x "$tools/rclone" ]; then
  curl -fsSL -o "$work/rclone.zip" https://downloads.rclone.org/rclone-current-linux-amd64.zip &&
    python3 -c 'import sys, zipfile; z = zipfile.ZipFile(sys.argv[1]); n = [x for x in z.namelist() if x.endswith("/rclone")][0]; open(sys.argv[2], "wb").write(z.read(n))' "$work/rclone.zip" "$tools/rclone" && chmod +x "$tools/rclone"
fi
[ -x "$tools/mc" ] || GOFLAGS= GOBIN="$tools" go install github.com/minio/mc@latest || echo "no mc here"
for x in aws s3cmd; do [ -x "$tools/venv/bin/$x" ] || { echo "no $x here"; exit 1; }; done
[ -x "$tools/rclone" ] || { echo "no rclone here"; exit 1; }
export PATH="$tools/venv/bin:$tools:$PATH" HOME="$work" AWS_EC2_METADATA_DISABLED=true
head -c 40000000 /dev/urandom >"$work/big"
mkdir -p "$work/tree/a b/c" && for i in $(seq 40); do echo "$i" >"$work/tree/a b/c/ü $i.txt"; done
cp "$work/big" "$work/tree/big"

python3 "$here/clients.py" || bad=$((bad + $?))

aws --version
aws configure set default.s3.signature_version s3v4
aws configure set default.s3.addressing_style path
ok "aws cp" aws s3 cp "$work/big" s3://files/aws/big
ok "aws cp back" aws s3 cp s3://files/aws/big "$work/back"
ok "aws the same" cmp "$work/big" "$work/back"
ok "aws sync" aws s3 sync "$work/tree" s3://files/aws/tree
ok "aws sync back" aws s3 sync s3://files/aws/tree "$work/tree2"
ok "aws the same tree" diff -r "$work/tree" "$work/tree2"
ok "aws mv" aws s3 mv s3://files/aws/big s3://other/moved
ok "aws from a pipe" bash -c "aws s3 cp - s3://files/aws/pipe <'$work/big'"
ok "aws ls" aws s3 ls --recursive s3://files/aws/
ok "aws presign" bash -c 'curl -fsS "$(aws s3 presign s3://other/moved)" | cmp - "$1"' - "$work/big"
ok "aws rm" aws s3 rm --recursive s3://files/aws/
no "aws a foreign bucket" aws s3 ls s3://foreign/

(mkdir -p "$tools/js" && cd "$tools/js" && [ -d node_modules/minio ] || bun add @aws-sdk/client-s3 @aws-sdk/lib-storage @aws-sdk/s3-request-presigner minio >/dev/null 2>&1)
cp "$here/clients.js" "$tools/js/clients.js"
bun "$tools/js/clients.js" || bad=$((bad + $?))

export RCLONE_CONFIG_P_TYPE=s3 RCLONE_CONFIG_P_PROVIDER=Other RCLONE_CONFIG_P_ACCESS_KEY_ID="$AWS_ACCESS_KEY_ID" \
  RCLONE_CONFIG_P_SECRET_ACCESS_KEY="$AWS_SECRET_ACCESS_KEY" RCLONE_CONFIG_P_ENDPOINT="$S3_ENDPOINT" RCLONE_CONFIG_P_REGION=us-east-1
rclone version | head -1
ok "rclone copy" rclone copy --s3-upload-cutoff 10M --s3-chunk-size 5M "$work/tree" p:files/rclone
ok "rclone check" rclone check --download "$work/tree" p:files/rclone
ok "rclone copy inside" rclone copy p:files/rclone p:other/rclone
ok "rclone check inside" rclone check p:files/rclone p:other/rclone
ok "rclone from a pipe" bash -c "rclone rcat p:files/rcat <'$work/big'"
ok "rclone the same" bash -c "rclone cat p:files/rcat | cmp - '$work/big'"
ok "rclone link" bash -c "curl -fsS \"\$(rclone link p:files/rcat)\" | cmp - '$work/big'"
ok "rclone sync that deletes" rclone sync "$work/tree/a b" p:files/rclone
ok "rclone purge" rclone purge p:other/rclone
no "rclone a foreign bucket" rclone lsf --retries 1 p:foreign

ini="$work/s3cfg"
printf '[default]\naccess_key = %s\nsecret_key = %s\nhost_base = %s\nhost_bucket = %s\nuse_https = False\nbucket_location = us-east-1\n' "$AWS_ACCESS_KEY_ID" "$AWS_SECRET_ACCESS_KEY" "$S3_HOST" "$S3_HOST" >"$ini"
s3cmd --version
ok "s3cmd put" s3cmd -c "$ini" put "$work/big" "s3://files/s3cmd/b ü"
ok "s3cmd get" s3cmd -c "$ini" get --force "s3://files/s3cmd/b ü" "$work/back"
ok "s3cmd the same" cmp "$work/big" "$work/back"
ok "s3cmd sync" s3cmd -c "$ini" sync "$work/tree/" s3://files/s3cmd/tree/
ok "s3cmd cp" s3cmd -c "$ini" cp "s3://files/s3cmd/b ü" s3://other/s3cmd
ok "s3cmd ls" s3cmd -c "$ini" ls -r s3://files/s3cmd/
ok "s3cmd del" s3cmd -c "$ini" del -r --force s3://files/s3cmd/
no "s3cmd a foreign bucket" s3cmd -c "$ini" ls s3://foreign

if command -v mc >/dev/null; then
  mc --version | head -1
  ok "mc alias" mc alias set p "$S3_ENDPOINT" "$AWS_ACCESS_KEY_ID" "$AWS_SECRET_ACCESS_KEY" --api s3v4 --path on
  ok "mc cp" mc cp "$work/big" p/files/mc/big
  ok "mc cat" bash -c "mc cat p/files/mc/big | cmp - '$work/big'"
  ok "mc mirror" mc mirror "$work/tree" p/files/mc/tree
  ok "mc diff" bash -c "test -z \"\$(mc diff '$work/tree' p/files/mc/tree)\""
  ok "mc from a pipe" bash -c "mc pipe p/files/mc/pipe <'$work/big'"
  ok "mc cp inside" mc cp p/files/mc/big p/other/mc
  ok "mc rm" mc rm --recursive --force p/files/mc/
  no "mc a foreign bucket" mc ls p/foreign/
fi

if [ -n "${S3CONF:-}" ]; then
  "$S3CONF" -endpoint "$S3_ENDPOINT" -key "$AWS_ACCESS_KEY_ID" -secret "$AWS_SECRET_ACCESS_KEY" -workers 6 -md "$tools/conf.md"
  sed -n '1,200p' "$tools/conf.md"
fi
echo "failed: $bad"
exit "$((bad > 0))"
