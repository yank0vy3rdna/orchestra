# Orchestra agent image: everything Claude Code needs to work on a project.
FROM ubuntu:24.04

ARG TARGETARCH
ARG GO_VERSION=1.26.1
ARG NODE_MAJOR=22
ENV DEBIAN_FRONTEND=noninteractive \
    LANG=C.UTF-8 \
    LC_ALL=C.UTF-8 \
    PATH=/usr/local/go/bin:/home/agent/go/bin:/home/agent/.local/bin:/home/agent/.npm-global/bin:$PATH \
    DISABLE_AUTOUPDATER=1 \
    IS_SANDBOX=1

RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl wget gnupg lsb-release sudo tini locales \
      git git-lfs openssh-client rsync jq ripgrep fd-find unzip zip xz-utils less vim nano tmux htop \
      procps psmisc iproute2 iputils-ping dnsutils netcat-openbsd \
      build-essential pkg-config make cmake \
      python3 python3-pip python3-venv python3-dev pipx \
      sqlite3 postgresql-client redis-tools \
    && rm -rf /var/lib/apt/lists/*

# Docker engine (for docker-in-docker), GitHub CLI, Node.js
RUN install -m 0755 -d /etc/apt/keyrings \
    && curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc \
    && echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $(. /etc/os-release && echo $VERSION_CODENAME) stable" > /etc/apt/sources.list.d/docker.list \
    && curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg -o /etc/apt/keyrings/githubcli.gpg \
    && echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/githubcli.gpg] https://cli.github.com/packages stable main" > /etc/apt/sources.list.d/github-cli.list \
    && curl -fsSL https://deb.nodesource.com/setup_${NODE_MAJOR}.x | bash - \
    && apt-get update && apt-get install -y --no-install-recommends \
      docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin \
      gh nodejs \
    && rm -rf /var/lib/apt/lists/*

# Go
RUN arch="${TARGETARCH:-$(dpkg --print-architecture)}" \
    && curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-${arch}.tar.gz" | tar -C /usr/local -xz

# Claude Code + JS package managers
RUN npm install -g @anthropic-ai/claude-code && corepack enable && npm cache clean --force

# Playwright + Chromium for screenshots of previews (orchestra-screenshot)
ENV PLAYWRIGHT_BROWSERS_PATH=/ms-playwright NODE_PATH=/usr/lib/node_modules
RUN npm install -g playwright && npx playwright install --with-deps chromium \
    && chmod -R a+rx /ms-playwright && npm cache clean --force && rm -rf /var/lib/apt/lists/*

# GitHub SSH host keys from the TLS-verified meta API
RUN curl -fsSL https://api.github.com/meta | jq -r '.ssh_keys[] | "github.com " + .' > /etc/ssh/ssh_known_hosts

# Non-root agent user with passwordless sudo (the base image ships "ubuntu" with uid 1000)
RUN userdel -r ubuntu 2>/dev/null || true \
    && useradd -m -u 1000 -s /bin/bash agent \
    && usermod -aG docker agent \
    && echo "agent ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/agent && chmod 0440 /etc/sudoers.d/agent \
    && mkdir -p /home/agent/workspace /home/agent/.ssh && chmod 700 /home/agent/.ssh \
    && printf 'export PATH=/usr/local/go/bin:$HOME/go/bin:$HOME/.local/bin:$HOME/.npm-global/bin:$PATH\ncd ~/workspace 2>/dev/null || true\n' >> /home/agent/.bashrc \
    && printf 'prefix=/home/agent/.npm-global\n' > /home/agent/.npmrc \
    && chown -R agent:agent /home/agent

COPY entrypoint.sh /usr/local/bin/orchestra-entrypoint
RUN chmod +x /usr/local/bin/orchestra-entrypoint

WORKDIR /home/agent/workspace
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/orchestra-entrypoint"]
CMD ["sleep", "infinity"]
