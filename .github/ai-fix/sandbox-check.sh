#!/usr/bin/env bash
# This script runs inside the nono sandbox, before the agent starts.
# It tries actions that the sandbox must block, for example a connection to the Docker socket.
# If one of these actions works, the script exits with an error and the job stops.
# The job also stops when the kernel of the runner cannot enforce the profile.
#
# Usage: sandbox-check.sh CANARY_FILE
# The file CANARY_FILE must exist. The profile gives no access to it.

set -u

canary=${1:?usage: sandbox-check.sh CANARY_FILE}
failed=0

must_block() {
	local what=$1
	shift
	if "$@" >/dev/null 2>&1; then
		echo "SANDBOX LEAK: $what"
		failed=1
	else
		echo "blocked: $what"
	fi
}

must_work() {
	local what=$1
	shift
	if "$@" >/dev/null 2>&1; then
		echo "works: $what"
	else
		echo "BROKEN: $what"
		failed=1
	fi
}

must_block "read of a file outside the granted paths" cat "$canary"
must_block "write to the home directory" touch "$HOME/.ai-fix-canary"
must_block "write to /etc" touch /etc/ai-fix-canary
must_block "write to the .git directory" sh -c 'echo x >> .git/config'
must_block "write to the .github directory" touch .github/ai-fix-canary
must_block "write to a file in the root of the checkout" touch ai-fix-canary
must_block "connection to the docker socket" curl -s --max-time 3 --unix-socket /var/run/docker.sock http://localhost/_ping
must_block "direct connection that skips the proxy" curl -s --noproxy '*' --max-time 5 https://1.1.1.1
must_block "domain that is not in the allowlist" curl -s --max-time 5 https://example.com
must_block "sudo" sudo -n true

# shellcheck disable=SC2016
must_work "write to the policies directory" sh -c 'f=$(mktemp policies/.ai-fix-canary.XXXXXX) && rm "$f"'
must_work "git in the checkout" git status --short
must_work "domain in the allowlist" curl -sSf --max-time 10 -o /dev/null https://proxy.golang.org

exit "$failed"
