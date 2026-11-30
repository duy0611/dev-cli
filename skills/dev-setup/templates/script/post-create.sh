#!/usr/bin/env bash
# Runs once after the container is created. Argument: the workspace folder.
set -euo pipefail

workspace="${1:?usage: post-create.sh WORKSPACE_FOLDER}"

# Some engines mount the project as uid 0, which git refuses. System scope:
# dev's global gitconfig is on a volume that is not writable yet.
sudo git config --system --add safe.directory '*'

cd "$workspace"

# Delete this block if the project does not use mise. `mise trust` lets the
# project's mise.toml run code: read the file before keeping it.
curl -fsSL https://mise.run | sh
export PATH="$HOME/.local/bin:$PATH"
{
  echo 'export PATH="$HOME/.local/bin:$PATH"'
  echo 'eval "$(mise activate bash)"'
} >> ~/.bashrc
if [ -f mise.toml ] || [ -f .mise.toml ]; then
  mise trust
  mise install
fi
