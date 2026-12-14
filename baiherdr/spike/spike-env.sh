#!/bin/sh
set -a; . "$HOME/Projects/lablup/backend.ai/devlab.env"; set +a
exec "$(dirname "$0")/spike" tunnel "$1"
