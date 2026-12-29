#!/bin/sh
set -eu

# Probe the local listener with the same authority the server trusts.
host=${APP_BASE_URL#*://}
host=${host%%[/?#]*}
exec wget -qO- --no-proxy --header="Host: ${host##*@}" "http://127.0.0.1:${PORT:-8080}/health/$1"
