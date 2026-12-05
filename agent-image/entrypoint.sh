#!/bin/bash
# Runs as root when a session container starts.
set -u

# The home directory is a named volume; make sure it belongs to the agent.
mkdir -p /home/agent/workspace /home/agent/.ssh
chown agent:agent /home/agent /home/agent/workspace /home/agent/.ssh
chmod 700 /home/agent/.ssh

if [ "${ORCHESTRA_DIND:-0}" = "1" ]; then
  # cgroup v2 nesting (same trick as the official docker:dind image)
  if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
    mkdir -p /sys/fs/cgroup/init
    xargs -rn1 < /sys/fs/cgroup/cgroup.procs > /sys/fs/cgroup/init/cgroup.procs 2>/dev/null || :
    sed -e 's/ / +/g' -e 's/^/+/' < /sys/fs/cgroup/cgroup.controllers > /sys/fs/cgroup/cgroup.subtree_control 2>/dev/null || :
  fi
  rm -f /var/run/docker.pid
  dockerd --group docker > /var/log/dockerd.log 2>&1 &
  for _ in $(seq 1 30); do
    docker info > /dev/null 2>&1 && break
    sleep 1
  done
fi

touch /tmp/orchestra-ready
exec "$@"
