# Shared by Windows candidate scripts. Never points output at the live downloads.
xt_candidate_init() {
    local xt_source="$1" xt_entry="$2"
    shift 2
    local xt_support
    xt_support="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
    if [[ "${XT_CANDIDATE_SOURCE:-}" != "$xt_source" ]]; then
        exec python3 "$xt_support/windows-candidate.py" --source "$xt_source" --entry "$xt_entry" -- "$@"
    fi
    python3 "$xt_support/windows-candidate.py" --validate-worker "$xt_source" || return
    export GOPROXY=off GOTOOLCHAIN=local GOFLAGS='-mod=readonly -p=1 -buildvcs=false'
}
