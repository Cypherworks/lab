#!/usr/bin/env bash
# Installs gstack for the user who runs it, at one commit of its repository,
# with the settings given. Its own hooks, updater and browser stay off, as
# Claude Code's managed settings hold the hooks and the caller the version.
# Prints a line if it installed something, and nothing if that was done before.
#
#   install-gstack.sh <commit> [<setting>=<value> ...]
set -euo pipefail

commit=${1:?usage: install-gstack.sh <commit> [<setting>=<value> ...]}
folder=$HOME/.claude/skills/gstack
record=$HOME/.gstack/installed-by-workbench

if [[ -x $folder/setup && -f $record && $(<"$record") == "$*" ]]; then
  exit 0
fi

mkdir -p "$folder" "$HOME/.gstack"
cd "$folder"
git init -q
git fetch -q --depth 1 https://github.com/garrytan/gstack.git "$commit"
# Setup rewrites a few of its own files, which would stop a plain checkout.
git checkout -q --force --detach "$commit"

# Before setup, so that it never runs with telemetry on.
for setting in "${@:2}"; do
  GSTACK_SETUP_RUNNING=1 bin/gstack-config set "${setting%%=*}" "${setting#*=}" >&2
done

DO_NOT_TRACK=1 ./setup --host claude --pack core --no-prefix --no-team \
  --no-browser --no-harness-auto --no-destructive-guard \
  --no-timeline-stop-hook --no-plan-tune-hooks --no-skill-routing \
  --no-skill-contracts --no-ceo-review-gate </dev/null >&2

printf '%s\n' "$*" >"$record"
echo "installed gstack $commit"
