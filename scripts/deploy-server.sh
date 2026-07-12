#!/usr/bin/env bash
# deploy-server.sh - Deploy moonbunny server with mTLS, Lua, gRPC, and MCP
# Generates certs, configures server, packs binary, and starts service

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="${PROJECT_ROOT:-$SCRIPT_DIR/..}"
CERTS_DIR="${CERTS_DIR:-$PROJECT_ROOT/certs}"
BINARY="${BINARY:-$PROJECT_ROOT/bin/moonbunny}"
XIAOTU="${XIAOTU:-$PROJECT_ROOT/bin/xiaotu}"
CONFIG_FILE="${CONFIG_FILE:-$PROJECT_ROOT/moonbunny.json}"
SCRIPTS_DIR="${SCRIPTS_DIR:-$PROJECT_ROOT/scripts/examples}"
LOG_DIR="${LOG_DIR:-$PROJECT_ROOT/logs}"

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

log() { echo -e "${GREEN}[+]${NC} $1"; }
warn() { echo -e "${YELLOW}[!]${NC} $1"; }
error() { echo -e "${RED}[ERROR]${NC} $1"; exit 1; }
info() { echo -e "${BLUE}[i]${NC} $1"; }

# Default options
ENABLE_MTLS="${ENABLE_MTLS:-true}"
ENABLE_REMOTE_LOG="${ENABLE_REMOTE_LOG:-true}"
REMOTE_LOG_ENDPOINT="${REMOTE_LOG_ENDPOINT:-udp://localhost:5140}"
GRPC_PORT="${GRPC_PORT:-50051}"
MCP_PORT="${MCP_PORT:-50052}"
MCP_SSE_PATH="${MCP_SSE_PATH:-/}"
MAX_MEMORY_MB="${MAX_MEMORY_MB:-256}"
LUA_TIMEOUT="${LUA_TIMEOUT:-30}"
CORS_ORIGINS="${CORS_ORIGINS:-*}"
START_SERVER="${START_SERVER:-true}"
GENERATE_SCRIPTS="${GENERATE_SCRIPTS:-true}"

# Parse command line arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        --no-mtls) ENABLE_MTLS=false; shift ;;
        --mtls) ENABLE_MTLS=true; shift ;;
        --grpc-port) GRPC_PORT="$2"; shift 2 ;;
        --mcp-port) MCP_PORT="$2"; shift 2 ;;
        --remote-log-endpoint) REMOTE_LOG_ENDPOINT="$2"; shift 2 ;;
        --no-remote-log) ENABLE_REMOTE_LOG=false; shift ;;
        --max-memory) MAX_MEMORY_MB="$2"; shift 2 ;;
        --lua-timeout) LUA_TIMEOUT="$2"; shift 2 ;;
        --cors) CORS_ORIGINS="$2"; shift 2 ;;
        --no-start) START_SERVER=false; shift ;;
        --no-scripts) GENERATE_SCRIPTS=false; shift ;;
        --certs-dir) CERTS_DIR="$2"; shift 2 ;;
        --binary) BINARY="$2"; shift 2 ;;
        --xiaotu) XIAOTU="$2"; shift 2 ;;
        --help)
            echo "Usage: $0 [OPTIONS]"
            echo ""
            echo "Server Configuration:"
            echo "  --mtls / --no-mtls         Enable/disable mTLS (default: enabled)"
            echo "  --grpc-port PORT            gRPC port (default: 50051)"
            echo "  --mcp-port PORT             MCP HTTP port (default: 50052)"
            echo "  --cors ORIGINS              CORS origins (default: *)"
            echo ""
            echo "Lua Engine:"
            echo "  --max-memory MB             Max Lua memory in MB (default: 256)"
            echo "  --lua-timeout SEC           Lua script timeout in seconds (default: 30)"
            echo ""
            echo "Remote Logging:"
            echo "  --remote-log-endpoint URL   UDP endpoint (default: udp://localhost:5140)"
            echo "  --no-remote-log             Disable remote logging"
            echo ""
            echo "Deployment:"
            echo "  --no-start                  Configure only, don't start server"
            echo "  --no-scripts                Skip generating sample Lua scripts"
            echo "  --certs-dir DIR             Certificate directory (default: ./certs)"
            echo "  --binary PATH               Path to moonbunny binary"
            echo ""
            exit 0
            ;;
        *) error "Unknown option: $1" ;;
    esac
done

log "Moonbunny Server Deployment"
echo "============================"
echo ""

# Step 1: Build binaries if needed
if [ ! -f "$BINARY" ] || [ ! -f "$XIAOTU" ]; then
    log "Building binaries..."
    cd "$PROJECT_ROOT"
    go build -o bin/moonbunny ./cmd/moonbunny
    go build -o bin/xiaotu ./cmd/xiaotu
    log "Binaries built successfully"
fi

# Verify binaries exist
[ -f "$BINARY" ] || error "moonbunny binary not found at $BINARY"
[ -f "$XIAOTU" ] || error "xiaotu binary not found at $XIAOTU"

# Step 2: Generate certificates if mTLS enabled
if [ "$ENABLE_MTLS" = true ]; then
    log "Generating mTLS certificates..."
    bash "$SCRIPT_DIR/generate-certs.sh" --certs-dir "$CERTS_DIR" --force
    log "Certificates generated"
fi

# Step 3: Generate sample Lua scripts
if [ "$GENERATE_SCRIPTS" = true ]; then
    log "Generating sample Lua scripts..."
    mkdir -p "$SCRIPTS_DIR"
    
    cat > "$SCRIPTS_DIR/system_info.lua" << 'LUAEOF'
-- system_info.lua - Basic system information
-- Demonstrates: system.getenv, system.execute, io.*, string.format

local sys = system or {}
local io_mod = io or {}

-- Get environment info
local hostname = sys.execute and sys.execute("hostname") or "unknown"
local user = sys.getenv and sys.getenv("USER") or "unknown"
local pwd = sys.execute and sys.execute("pwd") or "unknown"

-- Format output
local info = string.format([[System Information:
  Hostname: %s
  User: %s
  Working Dir: %s
  Time: %s]], 
    hostname:gsub("%s+$", ""), 
    user:gsub("%s+$", ""), 
    pwd:gsub("%s+$", ""),
    os.date and os.date("%Y-%m-%d %H:%M:%S") or "unknown")

print(info)
LUAEOF

    cat > "$SCRIPTS_DIR/file_ops.lua" << 'LUAEOF'
-- file_ops.lua - File system operations
-- Demonstrates: io.open, io.read, io.write, io.lines, os.remove

local file_path = "/tmp/moonbunny_test.txt"

-- Write file
local f = io.open(file_path, "w")
if f then
    f:write("Hello from MoonBunny!\n")
    f:write("Timestamp: " .. (os.date and os.date("%s") or "0") .. "\n")
    f:close()
    print("File written: " .. file_path)
else
    print("Failed to write file")
    return
end

-- Read file
f = io.open(file_path, "r")
if f then
    local content = f:read("*a")
    f:close()
    print("File contents:")
    print(content)
end

-- List lines
print("Lines:")
for line in io.lines(file_path) do
    print("  - " .. line)
end

-- Cleanup
os.remove(file_path)
print("File cleaned up")
LUAEOF

    cat > "$SCRIPTS_DIR/network_utils.lua" << 'LUAEOF'
-- network_utils.lua - Network utilities (conceptual)
-- Demonstrates: os.execute for network operations, string parsing

local os_execute = os.execute

-- Check if host is reachable
local function ping_host(host)
    local cmd = string.format("ping -c 1 -W 2 %s 2>/dev/null", host)
    local result = os_execute(cmd)
    return result == 0
end

-- Get public IP (requires curl)
local function get_public_ip()
    local handle = io.popen("curl -s ifconfig.me 2>/dev/null")
    if handle then
        local ip = handle:read("*a")
        handle:close()
        return ip:gsub("%s+$", "")
    end
    return "unknown"
end

-- DNS lookup
local function dns_lookup(domain)
    local handle = io.popen(string.format("dig +short %s 2>/dev/null | head -1", domain))
    if handle then
        local ip = handle:read("*a")
        handle:close()
        return ip:gsub("%s+$", "")
    end
    return "unknown"
end

print("Network Utilities Test")
print("======================")

-- Test DNS
local test_domain = "example.com"
local ip = dns_lookup(test_domain)
print(string.format("DNS %s -> %s", test_domain, ip))

-- Test connectivity
local reachable = ping_host("8.8.8.8")
print(string.format("Google DNS reachable: %s", tostring(reachable)))

-- Get public IP
local public_ip = get_public_ip()
print(string.format("Public IP: %s", public_ip))
LUAEOF

    cat > "$SCRIPTS_DIR/string_utils.lua" << 'LUAEOF'
-- string_utils.lua - String manipulation utilities
-- Demonstrates: string.*, table.*

local StringUtils = {}

-- Split string by delimiter
function StringUtils.split(str, delimiter)
    local result = {}
    local pattern = string.format("([^%s]+)", delimiter)
    str:gsub(pattern, function(c) table.insert(result, c) end)
    return result
end

-- Trim whitespace
function StringUtils.trim(str)
    return str:match("^%s*(.-)%s*$")
end

-- Check if string starts with
function StringUtils.startswith(str, start)
    return str:sub(1, #start) == start
end

-- Check if string ends with
function StringUtils.endswith(str, ending)
    return ending == "" or str:sub(-#ending) == ending
end

-- Repeat string
function StringUtils.repeat_str(str, n)
    local result = ""
    for i = 1, n do
        result = result .. str
    end
    return result
end

-- URL encode
function StringUtils.url_encode(str)
    return str:gsub("([^%w%-%.%_%~])", function(c)
        return string.format("%%%02X", string.byte(c))
    end)
end

-- Test utilities
print("String Utilities Test")
print("=====================")

local test_str = "  Hello, MoonBunny World!  "
print("Original: '" .. test_str .. "'")
print("Trimmed: '" .. StringUtils.trim(test_str) .. "'")

local parts = StringUtils.split("one,two,three,four", ",")
print("Split by comma:")
for i, part in ipairs(parts) do
    print("  " .. i .. ": " .. part)
end

print("Starts with '  He': " .. tostring(StringUtils.startswith(test_str, "  He")))
print("Ends with '!  ': " .. tostring(StringUtils.endswith(test_str, "!  ")))

local repeated = StringUtils.repeat_str("ab", 5)
print("Repeat 'ab' 5x: " .. repeated)

local encoded = StringUtils.url_encode("hello world!@#")
print("URL encode: " .. encoded)
LUAEOF

    cat > "$SCRIPTS_DIR/data_processing.lua" << 'LUAEOF'
-- data_processing.lua - Data processing patterns
-- Demonstrates: table operations, JSON-like processing, loops

-- Simple CSV parser
local function parse_csv(csv_str)
    local rows = {}
    for line in csv_str:gmatch("[^\n]+") do
        local row = {}
        for field in line:gmatch("([^,]+)") do
            table.insert(row, field:match("^%s*(.-)%s*$"))
        end
        table.insert(rows, row)
    end
    return rows
end

-- Simple JSON-like object (using tables)
local function create_record(name, age, city)
    return {
        name = name,
        age = age,
        city = city,
        tostring = function(self)
            return string.format('{"name":"%s","age":%d,"city":"%s"}', 
                self.name, self.age, self.city)
        end
    }
end

-- Aggregate data
local function aggregate(records, field)
    local sum = 0
    local count = 0
    for _, rec in ipairs(records) do
        if rec[field] then
            sum = sum + rec[field]
            count = count + 1
        end
    end
    return sum, count, sum / count
end

print("Data Processing Test")
print("====================")

-- Create sample data
local csv_data = [[name,age,city
Alice,30,New York
Bob,25,San Francisco
Charlie,35,Seattle
Diana,28,Chicago]]

local records = parse_csv(csv_data)
print("Parsed records:")
for i, row in ipairs(records) do
    if i > 1 then  -- Skip header
        print(string.format("  %s: age=%s, city=%s", row[1], row[2], row[3]))
    end
end

-- Create objects
local people = {
    create_record("Alice", 30, "New York"),
    create_record("Bob", 25, "San Francisco"),
    create_record("Charlie", 35, "Seattle"),
}

print("\nJSON-like output:")
for _, person in ipairs(people) do
    print("  " .. tostring(person))
end

-- Calculate average age
local total_age, count, avg = aggregate(people, "age")
print(string.format("\nAverage age: %.1f (from %d records)", avg, count))
LUAEOF

    cat > "$SCRIPTS_DIR/cron_jobs.lua" << 'LUAEOF'
-- cron_jobs.lua - Scheduled task examples (conceptual)
-- Demonstrates: os.time, os.difftime, conditional logic

-- Get current time info
local now = os.time()
local date_info = os.date("*t", now)

print("Current Time")
print("============")
print(string.format("Date: %04d-%02d-%02d", date_info.year, date_info.month, date_info.day))
print(string.format("Time: %02d:%02d:%02d", date_info.hour, date_info.min, date_info.sec))
print(string.format("Day of week: %d (1=Sun)", date_info.wday))
print(string.format("Unix timestamp: %d", now))

-- Check if it's business hours
local is_business_hours = (date_info.hour >= 9 and date_info.hour < 17)
local is_weekday = (date_info.wday >= 2 and date_info.wday <= 6)

print("\nSchedule Checks")
print("===============")
print(string.format("Business hours (9-17): %s", tostring(is_business_hours)))
print(string.format("Weekday: %s", tostring(is_weekday)))

-- Simple cron matching (conceptual)
local function matches_cron(field, value)
    if field == "*" then return true end
    if field:find(",") then
        for v in field:gmatch("[^,]+") do
            if tonumber(v) == value then return true end
        end
        return false
    end
    if field:find("-") then
        local start, stop = field:match("(%d+)-(%d+)")
        return value >= tonumber(start) and value <= tonumber(stop)
    end
    return tonumber(field) == value
end

-- Example: "0 9-17 * * 1-5" (every hour from 9-17, Mon-Fri)
local minute_match = matches_cron("0", date_info.min)
local hour_match = matches_cron("9-17", date_info.hour)
local day_match = matches_cron("1-5", date_info.wday - 1)

print("\nCron Example: '0 9-17 * * 1-5'")
print(string.format("Minute match: %s", tostring(minute_match)))
print(string.format("Hour match: %s", tostring(hour_match)))
print(string.format("Day match: %s", tostring(day_match)))
print(string.format("Would execute: %s", tostring(minute_match and hour_match and day_match)))
LUAEOF

    log "Generated 6 sample Lua scripts in $SCRIPTS_DIR"
fi

# Step 4: Create log directory
mkdir -p "$LOG_DIR"

# Step 5: Configure server with xiaotu
log "Configuring server with xiaotu..."

# Set gRPC configuration
"$XIAOTU" set grpc.port "$GRPC_PORT"
"$XIAOTU" set grpc.bind "0.0.0.0"
"$XIAOTU" set grpc.max_connections "100"
"$XIAOTU" set grpc.timeout "30s"

# Set MCP configuration
"$XIAOTU" set mcp.port "$MCP_PORT"
"$XIAOTU" set mcp.bind "0.0.0.0"
"$XIAOTU" set mcp.sse_path "$MCP_SSE_PATH"
"$XIAOTU" set mcp.cors_origins "$CORS_ORIGINS"

# Set Lua configuration
"$XIAOTU" set lua.max_memory_mb "$MAX_MEMORY_MB"
"$XIAOTU" set lua.timeout_seconds "$LUA_TIMEOUT"
"$XIAOTU" set lua.script_paths "$SCRIPTS_DIR"

# Set auth/MTLS configuration
if [ "$ENABLE_MTLS" = true ]; then
    "$XIAOTU" set auth.mtls.enabled "true"
    "$XIAOTU" set auth.mtls.cert_file "$CERTS_DIR/server.crt"
    "$XIAOTU" set auth.mtls.key_file "$CERTS_DIR/server.key"
    "$XIAOTU" set auth.mtls.ca_cert_file "$CERTS_DIR/ca.crt"
    log "mTLS enabled with certificates"
else
    "$XIAOTU" set auth.mtls.enabled "false"
    warn "mTLS disabled - not recommended for production"
fi

# Set remote logging
if [ "$ENABLE_REMOTE_LOG" = true ]; then
    "$XIAOTU" set logging.remote_enabled "true"
    "$XIAOTU" set logging.remote_endpoint "$REMOTE_LOG_ENDPOINT"
    log "Remote logging enabled: $REMOTE_LOG_ENDPOINT"
else
    "$XIAOTU" set logging.remote_enabled "false"
fi

# Set local logging
"$XIAOTU" set logging.level "info"
"$XIAOTU" set logging.file "$LOG_DIR/moonbunny.log"

# Set jobs configuration
"$XIAOTU" set jobs.enabled "true"
"$XIAOTU" set jobs.max_concurrent "10"

# Validate configuration
log "Validating configuration..."
"$XIAOTU" validate || error "Configuration validation failed"

# Step 6: Pack configuration into binary
log "Packing configuration into binary..."
"$XIAOTU" pack "$BINARY" || error "Failed to pack configuration"

log "Configuration packed into $BINARY"

# Step 7: Start server if requested
if [ "$START_SERVER" = true ]; then
    log "Starting moonbunny server..."
    echo ""
    echo "Server Configuration:"
    echo "  gRPC:  0.0.0.0:$GRPC_PORT"
    echo "  MCP:   http://0.0.0.0:$MCP_PORT$MCP_SSE_PATH"
    echo "  mTLS:  $ENABLE_MTLS"
    echo "  Logs:  $LOG_DIR/moonbunny.log"
    echo ""
    echo "Press Ctrl+C to stop the server"
    echo ""
    
    exec "$BINARY"
else
    log "Server configured but not started"
    echo ""
    echo "To start the server:"
    echo "  $BINARY"
    echo ""
    echo "To test mTLS connection:"
    echo "  grpcurl -insecure -cert $CERTS_DIR/client.crt -key $CERTS_DIR/client.key \\"
    echo "    -cacert $CERTS_DIR/ca.crt localhost:$GRPC_PORT list"
fi
