#!/usr/bin/env bash
# teardown.sh - Clean up moonbunny deployment artifacts
# Removes generated files but preserves source code

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="${PROJECT_ROOT:-$SCRIPT_DIR/..}"

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

log() { echo -e "${GREEN}[+]${NC} $1"; }
warn() { echo -e "${YELLOW}[!]${NC} $1"; }

# Parse arguments
DRY_RUN="${DRY_RUN:-false}"
KEEP_CERTS="${KEEP_CERTS:-false}"
KEEP_CONFIG="${KEEP_CONFIG:-false}"

while [[ $# -gt 0 ]]; do
    case $1 in
        --dry-run) DRY_RUN=true; shift ;;
        --keep-certs) KEEP_CERTS=true; shift ;;
        --keep-config) KEEP_CONFIG=true; shift ;;
        --help)
            echo "Usage: $0 [OPTIONS]"
            echo ""
            echo "Options:"
            echo "  --dry-run      Show what would be deleted without deleting"
            echo "  --keep-certs   Keep generated certificates"
            echo "  --keep-config  Keep client and MCP configurations"
            echo "  -h, --help     Show this help"
            exit 0
            ;;
        *) echo "Unknown option: $1"; exit 1 ;;
    esac
done

log "Moonbunny Teardown"
echo "=================="
echo ""

# Directories to clean
declare -a DIRS_TO_REMOVE=(
    "$PROJECT_ROOT/logs"
    "$PROJECT_ROOT/certs"
    "$PROJECT_ROOT/client-config"
    "$PROJECT_ROOT/mcp-config"
    "$PROJECT_ROOT/bin"
)

# Files to clean
declare -a FILES_TO_REMOVE=(
    "$PROJECT_ROOT/.opencode.json"
    "$PROJECT_ROOT/.vscode/mcp.json"
)

# Build list of what to remove
declare -a ITEMS_TO_REMOVE=()

for dir in "${DIRS_TO_REMOVE[@]}"; do
    if [ -d "$dir" ]; then
        # Skip certs if keeping
        if [ "$KEEP_CERTS" = true ] && [[ "$dir" == *"certs"* ]]; then
            continue
        fi
        # Skip config dirs if keeping
        if [ "$KEEP_CONFIG" = true ] && [[ "$dir" == *"config"* ]]; then
            continue
        fi
        ITEMS_TO_REMOVE+=("$dir")
    fi
done

for file in "${FILES_TO_REMOVE[@]}"; do
    if [ -f "$file" ]; then
        ITEMS_TO_REMOVE+=("$file")
    fi
done

if [ ${#ITEMS_TO_REMOVE[@]} -eq 0 ]; then
    log "Nothing to clean up"
    exit 0
fi

log "Items to remove:"
for item in "${ITEMS_TO_REMOVE[@]}"; do
    echo "  - $item"
done

echo ""

if [ "$DRY_RUN" = true ]; then
    warn "Dry run - no files were deleted"
    exit 0
fi

# Confirm
read -p "Remove these items? (y/N) " -n 1 -r
echo ""

if [[ ! $REPLY =~ ^[Yy]$ ]]; then
    warn "Aborted"
    exit 0
fi

# Remove items
for item in "${ITEMS_TO_REMOVE[@]}"; do
    if [ -d "$item" ]; then
        rm -rf "$item"
        log "Removed directory: $item"
    elif [ -f "$item" ]; then
        rm -f "$item"
        log "Removed file: $item"
    fi
done

log "Teardown complete"
