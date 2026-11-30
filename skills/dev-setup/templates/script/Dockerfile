FROM mcr.microsoft.com/devcontainers/base:1-ubuntu-24.04

# The container mounts only the project, not this folder, so bake the script in.
COPY --chmod=0755 post-create.sh /usr/local/bin/post-create.sh
