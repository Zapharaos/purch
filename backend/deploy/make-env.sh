#!/usr/bin/env bash
# Creates the secrets file of the Purch stack on the server, once:
#
#   ssh dev@server 'bash -s' < deploy/make-env.sh you@example.com
#
# Every secret is generated on the server and never leaves it, except the
# administrator password, printed once at the end. Optional features are listed,
# commented out, to fill in later with an editor. Refuses to overwrite an
# existing file: secrets must stay stable (see README.md, "Secrets").
#
# Settings: PURCH_ENV_FILE (where to write, default
# /home/dev/matthieu/purch/.env, next to the stack's data).
set -euo pipefail

FILE=${PURCH_ENV_FILE:-/home/dev/matthieu/purch/.env}
EMAIL=${1:-}

[ -n "$EMAIL" ] || { echo "usage: make-env.sh <administrator e-mail>" >&2; exit 2; }
[ -e "$FILE" ] && { echo "$FILE already exists: not overwritten." >&2; exit 1; }
command -v openssl >/dev/null || { echo "openssl is required" >&2; exit 1; }

# Hexadecimal only: nothing to quote or escape in an env file.
secret() { openssl rand -hex "$1"; }

db_password=$(secret 24)
admin_password=$(secret 12)

mkdir -p "$(dirname "$FILE")"
umask 077
cat > "$FILE" <<EOF
# Purch secrets (created $(date +%F) by deploy/make-env.sh). Read by the stack's
# postgres and backend containers. Keep this file: changing a value has effects
# described in purch-backend/deploy/README.md.

# Database: the same value for Postgres and for the API.
POSTGRES_PASSWORD=$db_password
PURCH_POSTGRES_PASSWORD=$db_password

# Signing keys (login tokens, MCP tokens).
PURCH_AUTH_JWT_SIGNING_KEY=$(secret 48)
PURCH_MCP_TOKEN_SECRET=$(secret 48)

# Administrator account, created on first start.
PURCH_AUTH_SUPERUSER_USERNAME=$EMAIL
PURCH_AUTH_SUPERUSER_PASSWORD=$admin_password

# Sign-up page: false = closed. Set to true temporarily to let someone sign up.
PURCH_AUTH_REGISTRATION_ENABLED=false

# Optional: automatic reading of invoices (console.anthropic.com, API keys).
# PURCH_AI_API_KEY=

# Optional: forwarded e-mails (a dedicated mailbox with "+" sub-addressing).
# PURCH_MAIL_INBOX_ENABLED=true
# PURCH_MAIL_INBOX_ADDRESS=factures+{token}@example.com
# PURCH_MAIL_INBOX_IMAP_HOST=imap.example.com
# PURCH_MAIL_INBOX_IMAP_PORT=993
# PURCH_MAIL_INBOX_IMAP_USERNAME=factures@example.com
# PURCH_MAIL_INBOX_IMAP_PASSWORD=
EOF
chmod 600 "$FILE"

echo "Created $FILE (mode 600)."
echo "Administrator: $EMAIL"
echo "Password:      $admin_password"
echo "Keep this password (or change it in the app after signing in)."
