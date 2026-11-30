# Templates

- `devcontainer.json`: copy it to `<project>-dev/devcontainer.json` and create
  with `--config <project>-dev/devcontainer.json`, or to the project's own
  `.devcontainer/devcontainer.json`. The file must keep the name
  `devcontainer.json` (or `.devcontainer.json`).
- `agents.yaml`: copy it to `<project>-dev/agents.yaml` and pass
  `--agent-config <project>-dev/agents.yaml`, or to `.devcontainer/agents.yaml`.
- `script/`: a `devcontainer.json` that runs a `post-create.sh` after create,
  with the `Dockerfile` that bakes the script into the image. Copy all three
  to `<project>-dev/`; the sibling folder is not mounted into the container,
  so the script cannot be reached any other way.
