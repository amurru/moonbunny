-- listening_ports.lua - Socket enumeration via moonbunny / moonpi
-- Demonstrates: system.execute (stdout + exit-code capture), sudo detection,
-- building a port->process map from `ss -p`, robust parsing of ss's
-- version-dependent column layout.
--
-- Run via the moonbunny/moonpi MCP "execute_lua" tool.

local sys = system or {}

-- Run a command, return combined stdout+stderr trimmed, or nil.
local function sh(cmd)
    if not sys.execute then return nil end
    local out = sys.execute(cmd .. " 2>&1")
    if out == nil then return nil end
    return (tostring(out):gsub("^%s+", ""):gsub("%s+$", ""))
end

-- Return a command's exit code (0-255) or nil.
local function rc(cmd)
    if not sys.execute then return nil end
    local out = sys.execute(cmd .. " >/dev/null 2>&1; printf 'RC%d' \"$?\"")
    if not out then return nil end
    local code = out:match("RC(%d+)$")
    return code and tonumber(code) or nil
end

-- Use sudo for process-name resolution only if passwordless sudo is available.
local SUDO = (rc("sudo -n true") == 0) and "sudo -n " or ""

-- List listening sockets for an ss flag (e.g. "-tln"); local addr is field 4.
local function listening(flag)
    local out = sh("ss " .. flag .. " -H 2>/dev/null | awk '{print $4}'")
    local rows, seen = {}, {}
    if not out or out == "" then return rows end
    for la in out:gmatch("[^\r\n]+") do
        if la ~= "" and la:find(":") then
            local port = la:match(":(%d+)$") or "?"
            local addr = la:gsub(":(%d+)$", "")
            local key = addr .. ":" .. port
            if not seen[key] then seen[key] = true; table.insert(rows, {addr = addr, port = port}) end
        end
    end
    table.sort(rows, function(a, b) return tonumber(a.port) < tonumber(b.port) end)
    return rows
end

-- Build a port -> process-name map from `ss -p` (needs root; sudo when possible).
-- Regex tolerates 1+ parens across ss versions: users:( ... "name"
local function procMap(protoFlag)
    local out = sh(SUDO .. "ss " .. protoFlag .. " -H 2>/dev/null")
    local m = {}
    if not out or out == "" then return m end
    for line in out:gmatch("[^\r\n]+") do
        local port = line:match(":([0-9]+)%s")
        local proc = line:match('users:%([^"]*"([^"]+)"')
        if port and proc then m[port] = proc end
    end
    return m
end

print("==========================================================")
print("              LISTENING PORTS  (via moonbunny/moonpi)")
print("==========================================================")

if rc("command -v ss") ~= 0 then
    print("  'ss' (iproute2) is not available; install iproute2 or use netstat.")
    print("==========================================================")
    return
end

print("  Process names: " .. (SUDO ~= "" and "via sudo (NOPASSWD)" or "unavailable (need root)"))

local function show(label, rows, pmap)
    print("----------------------------------------------------------")
    print(string.format("  %s (%d):", label, #rows))
    if #rows == 0 then print("    (none)"); return end
    print(string.format("    %-24s %-7s %s", "ADDRESS", "PORT", "PROCESS"))
    for _, r in ipairs(rows) do
        print(string.format("    %-24s %-7s %s", r.addr, r.port, pmap[r.port] or "-"))
    end
end

show("LISTENING TCP", listening("-tln"), procMap("-tlnHp"))
show("LISTENING UDP", listening("-uln"), procMap("-ulnHp"))

print("----------------------------------------------------------")
print("  ESTABLISHED TCP connections:")
-- With `state established` the State column is dropped, so local/peer are the
-- last two fields -> use $(NF-1) and $NF regardless of column count.
local est = sh("ss -tnH state established 2>/dev/null | awk '{print $(NF-1)\" -> \"$NF}'")
if not est or est == "" then
    print("    (none)")
else
    for line in est:gmatch("[^\r\n]+") do print("    " .. line) end
end
print("==========================================================")
