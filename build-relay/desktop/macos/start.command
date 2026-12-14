#!/bin/bash
set -euo pipefail
cd -- "$(dirname -- "$0")"
exec ./xt-build agent --config agent.json
