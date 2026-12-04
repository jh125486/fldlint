package automerge

// expected is dependabot-auto-merge.yml as Canonical renders it: comments and
// blank lines removed, action SHAs, the Task and Go versions and their recorded
// hashes replaced by placeholders. Change it together with the workflow.
const expected = `
name: Dependabot auto-merge
on:
  pull_request:
    types: [opened, synchronize, reopened, edited]
permissions: {}
concurrency:
  group: dependabot-auto-merge-${{ github.event.pull_request.number }}
  cancel-in-progress: true
jobs:
  build-verifier:
    if: >-
      github.event.pull_request.user.login == 'dependabot[bot]'
      && github.event.sender.id == 49699333
    runs-on: ubuntu-latest
    timeout-minutes: 10
    permissions:
      contents: read
    outputs:
      commits-sha256: ${{ steps.hash.outputs.commits-sha256 }}
      pins-sha256: ${{ steps.hash.outputs.pins-sha256 }}
    steps:
      - name: Check out the verifier sources
        uses: actions/checkout@<sha>
        with:
          ref: ${{ github.event.pull_request.base.sha }}
          sparse-checkout: |
            /tools/
            /Taskfile.yml
          sparse-checkout-cone-mode: false
          persist-credentials: false
      - name: Install Task
        uses: arduino/setup-task@<sha>
        with:
          version: <task-version>
      - name: Verify the Task binary
        run: |
          set -euo pipefail
          # Task <task-version> linux_amd64 binary (task_linux_amd64.tar.gz)
          echo "<task-sha256>  $(command -v task)" | sha256sum -c -
      - name: Install Go from go.dev
        run: |
          set -euo pipefail
          # Go <go-version> linux_amd64 (sha256 as published at https://go.dev/dl/)
          curl -fsSLo "$RUNNER_TEMP/go.tgz" https://go.dev/dl/go<go-version>.linux-amd64.tar.gz
          echo "<go-sha256>  $RUNNER_TEMP/go.tgz" | sha256sum -c -
          tar -C "$RUNNER_TEMP" -xzf "$RUNNER_TEMP/go.tgz"
          echo "$RUNNER_TEMP/go/bin" >> "$GITHUB_PATH"
      - name: Build the verifiers
        run: task verifiers:build
      - name: Hash the verifiers
        id: hash
        run: |
          set -euo pipefail
          commits=$(sha256sum tmp/bin/verify-pr-commits)
          pins=$(sha256sum tmp/bin/verify-action-pins)
          echo "commits-sha256=${commits%% *}" >> "$GITHUB_OUTPUT"
          echo "pins-sha256=${pins%% *}" >> "$GITHUB_OUTPUT"
      - name: Upload the verifiers
        uses: actions/upload-artifact@<sha>
        with:
          name: dependabot-verifiers
          path: tmp/bin/
          if-no-files-found: error
          retention-days: 1
  auto-merge:
    needs: build-verifier
    if: >-
      !cancelled()
      && github.event.pull_request.user.login == 'dependabot[bot]'
      && github.event.sender.id == 49699333
    runs-on: ubuntu-latest
    timeout-minutes: 10
    permissions:
      contents: write
      pull-requests: write
    steps:
      - name: Check that the pull request leaves this workflow alone
        id: files
        env:
          REPO: ${{ github.repository }}
          PR_NUMBER: ${{ github.event.pull_request.number }}
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        run: |
          set -euo pipefail
          touched=true
          if files=$(gh api "repos/${REPO}/pulls/${PR_NUMBER}/files" --paginate --jq '.[] | .filename, (.previous_filename // empty)') \
            && ! grep -qxF '.github/workflows/dependabot-auto-merge.yml' <<<"$files"; then
            touched=false
          fi
          echo "touched=$touched" >> "$GITHUB_OUTPUT"
      - name: Fetch Dependabot metadata
        id: metadata
        if: steps.files.outputs.touched == 'false'
        uses: dependabot/fetch-metadata@<sha>
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
      - name: Decide eligibility
        id: gate
        env:
          UPDATE_TYPE: ${{ steps.metadata.outputs.update-type }}
          ECOSYSTEM: ${{ steps.metadata.outputs.package-ecosystem }}
          DEPS_JSON: ${{ steps.metadata.outputs.updated-dependencies-json }}
        run: |
          set -euo pipefail
          eligible=false
          if [ "$UPDATE_TYPE" != "version-update:semver-major" ] \
            && [ -n "$DEPS_JSON" ] \
            && [ "$(jq 'length' <<<"$DEPS_JSON")" -gt 0 ] \
            && jq -e 'all(.[]; .updateType == "version-update:semver-patch" or .updateType == "version-update:semver-minor")' <<<"$DEPS_JSON" >/dev/null; then
            eligible=true
          fi
          echo "eligible=$eligible" >> "$GITHUB_OUTPUT"
          echo "pins=$([ "$ECOSYSTEM" = github_actions ] && echo true || echo false)" >> "$GITHUB_OUTPUT"
      - name: Download the verifiers
        if: steps.gate.outputs.eligible == 'true'
        uses: actions/download-artifact@<sha>
        with:
          name: dependabot-verifiers
          path: ${{ runner.temp }}/verifiers
      - name: Check the verifiers against the build job's hashes
        if: steps.gate.outputs.eligible == 'true'
        env:
          BUILD_RESULT: ${{ needs.build-verifier.result }}
          COMMITS_SHA256: ${{ needs.build-verifier.outputs.commits-sha256 }}
          PINS_SHA256: ${{ needs.build-verifier.outputs.pins-sha256 }}
        run: |
          set -euo pipefail
          [ "$BUILD_RESULT" = success ] || { echo "::error::the build-verifier job did not succeed"; exit 1; }
          hex='^[0-9a-f]{64}$'
          [[ $COMMITS_SHA256 =~ $hex && $PINS_SHA256 =~ $hex ]] || { echo "::error::the build job did not report both hashes"; exit 1; }
          dir="$RUNNER_TEMP/verifiers"
          printf '%s  %s\n' "$COMMITS_SHA256" "$dir/verify-pr-commits" "$PINS_SHA256" "$dir/verify-action-pins" | sha256sum -c -
          chmod 500 "$dir/verify-pr-commits" "$dir/verify-action-pins"
      - name: Verify every commit is a verified Dependabot commit
        if: steps.gate.outputs.eligible == 'true'
        env:
          REPO: ${{ github.repository }}
          PR_NUMBER: ${{ github.event.pull_request.number }}
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        run: |
          set -euo pipefail
          gh api "repos/${REPO}/pulls/${PR_NUMBER}/commits" --paginate --slurp \
            | "$RUNNER_TEMP/verifiers/verify-pr-commits"
      - name: Verify action pins match upstream tags
        if: steps.gate.outputs.eligible == 'true' && steps.gate.outputs.pins == 'true'
        env:
          PR_URL: ${{ github.event.pull_request.html_url }}
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        run: |
          set -euo pipefail
          gh pr diff "$PR_URL" | "$RUNNER_TEMP/verifiers/verify-action-pins"
      - name: Enable squash auto-merge
        if: steps.gate.outputs.eligible == 'true'
        env:
          PR_URL: ${{ github.event.pull_request.html_url }}
          HEAD_SHA: ${{ github.event.pull_request.head.sha }}
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        run: gh pr merge --auto --squash --match-head-commit "$HEAD_SHA" "$PR_URL"
      - name: Disable auto-merge when ineligible or failed
        if: failure() || steps.gate.outputs.eligible != 'true'
        env:
          PR_URL: ${{ github.event.pull_request.html_url }}
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        run: |
          gh pr merge --disable-auto "$PR_URL" || echo "disable-auto returned an error; checking state"
          # gh prints an empty line (not "null") for a JSON null, so test the
          # boolean and fail closed on anything but exactly "true".
          off=$(gh pr view "$PR_URL" --json autoMergeRequest --jq '.autoMergeRequest == null')
          if [ "$off" != "true" ]; then
            echo "::error::auto-merge is not confirmed off (got: '$off')"
            exit 1
          fi
  disarm:
    if: >-
      github.event.pull_request.user.login == 'dependabot[bot]'
      && github.event.sender.id != 49699333
    runs-on: ubuntu-latest
    timeout-minutes: 10
    permissions:
      contents: write
      pull-requests: write
    steps:
      - name: Disable auto-merge and verify
        env:
          PR_URL: ${{ github.event.pull_request.html_url }}
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        run: |
          gh pr merge --disable-auto "$PR_URL" || echo "disable-auto returned an error; checking state"
          # gh prints an empty line (not "null") for a JSON null, so test the
          # boolean and fail closed on anything but exactly "true".
          off=$(gh pr view "$PR_URL" --json autoMergeRequest --jq '.autoMergeRequest == null')
          if [ "$off" != "true" ]; then
            echo "::error::auto-merge is not confirmed off (got: '$off')"
            exit 1
          fi
`
