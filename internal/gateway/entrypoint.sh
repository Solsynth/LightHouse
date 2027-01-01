#!/bin/sh
# One image ships both Gateway binaries: the gateway is the default process, and
# `relay` selects the L4 relay node. Anything else is passed to the gateway.
set -e

case "${1:-}" in
  relay) shift; exec /app/relay "$@" ;;
  gateway) shift; exec /app/gateway "$@" ;;
  *) exec /app/gateway "$@" ;;
esac
