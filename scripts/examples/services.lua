-- services.lua - systemd service enumeration via moonbunny / moonpi
-- Demonstrates: system.execute + io, graceful detection of non-systemd hosts,
-- awk-reformatted parsing of `systemctl list-units` into a table.
--
-- Run via the moonbunny/moonpi MCP "execute_lua" tool.

local sys = system or {}
local SEP = "|||"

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

-- Parse "a|||b|||...|||<n>" lines into {a,b,...} row tables.
local function parseSep(out, n)
    local rows = {}
    if not out or out == "" then return rows end
    local pat = "([^|]+)"
    for _ = 2, n do pat = pat .. SEP .. "([^|]+)" end
    for line in out:gmatch("[^\r\n]+") do
        local t = {line:match(pat)}
        if t and #t == n then table.insert(rows, t) end
    end
    return rows
end

-- Query `systemctl list-units` for services in a given state (failed/running/...).
local function units(state)
    local out = sh("systemctl list-units --type=service --state=" .. state ..
        " --no-legend --no-pager --plain 2>/dev/null | " ..
        "awk '{print $1\"" .. SEP .. "\"$2\"" .. SEP .. "\"$3\"" .. SEP .. "\"$4}'")
    return parseSep(out, 4)
end

print("==========================================================")
print("              SERVICES (systemd)  (via moonbunny/moonpi)")
print("==========================================================")

local init = sh("ps -p 1 -o comm=") or "unknown"
print("  PID 1 (init): " .. init)
if init ~= "systemd" then
    print("  This host does not boot with systemd; service enumeration skipped.")
    print("==========================================================")
    return
end
if rc("command -v systemctl") ~= 0 then
    print("  systemctl not found; cannot enumerate services.")
    print("==========================================================")
    return
end

local state = sh("systemctl is-system-running 2>/dev/null") or "unknown"
local enabledCount = sh(
    "systemctl list-unit-files --type=service --state=enabled --no-legend --no-pager 2>/dev/null | wc -l") or "?"
print(string.format("  System state: %s   Enabled services: %s", state, enabledCount))

local function show(label, rows, limit)
    print("----------------------------------------------------------")
    print(string.format("  %s (%d):", label, #rows))
    if #rows == 0 then print("    (none)"); return end
    print(string.format("    %-42s %-8s %-8s %s", "UNIT", "LOAD", "ACTIVE", "SUB"))
    limit = limit or #rows
    for i = 1, math.min(limit, #rows) do
        local r = rows[i]
        print(string.format("    %-42s %-8s %-8s %s", r[1], r[2], r[3], r[4]))
    end
    if #rows > limit then print(string.format("    ... and %d more", #rows - limit)) end
end

show("FAILED SERVICES", units("failed"))
show("RUNNING SERVICES (top 20)", units("running"), 20)
print("==========================================================")
