#!/bin/sh
# Run on Linux from the repository root. PostgreSQL utilities, Docker and Go must be available.
set -eu
if [ "$#" -eq 0 ]; then
    checkpoints=../AEGIS-v0.4.0-endurance
    if [ -e "$checkpoints/soak-7200.json" ] || [ -e "$checkpoints/soak-14400.json" ]; then
        set -- "$checkpoints/soak-7200.json" "$checkpoints/soak-14400.json"
    fi
fi
sh integration/verify_v030.sh "$@"
for suite in agent_config_v040 agent_v040 migration_v5; do
    echo "RUN python3 integration/$suite.py"
    python3 "integration/$suite.py"
done
echo 'PASS archive runtime, configuration and v4-to-current migration'
