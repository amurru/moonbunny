-- processes.lua - Process enumeration via moonbunny / moonpi
-- Demonstrates: system.execute (stdout + exit-code capture), awk-reformatted
-- parsing into a separator-delimited table, and graceful fallbacks.
--
-- Run via the moonbunny/moonpi MCP "execute_lua" tool.

local sys = system or {}
local SEP = "|||"  -- field separator injected by awk between ps columns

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

print("==========================================================")
print("              PROCESSES  (via moonbunny/moonpi)")
print("==========================================================")

if rc("command -v ps") ~= 0 then
    print("  'ps' is not available on this host.")
    print("==========================================================")
    return
end

local total   = sh("ps -e --no-headers | wc -l") or "?"
local zombies = sh("ps -eo stat= --no-headers | grep -c '^Z'") or "0"
print(string.format("  Total processes: %s   Zombies: %s", total, zombies))

-- Top N processes sorted by a ps sort key (e.g. %cpu / %mem).
local function top(sortKey, label, limit)
    local out = sh(string.format(
        "ps -eo pid=,user=,%%cpu=,%%mem=,comm= --sort=-%s --no-headers | head -%d "
        .. "| awk '{print $1\"" .. SEP .. "\"$2\"" .. SEP .. "\"$3\"" .. SEP
        .. "\"$4\"" .. SEP .. "\"$5}'",
        sortKey, limit))
    local rows = parseSep(out, 5)
    print("----------------------------------------------------------")
    print(string.format("  Top %d by %s:", #rows, label))
    print(string.format("    %-7s %-12s %6s %6s  %s", "PID", "USER", "%CPU", "%MEM", "COMMAND"))
    for _, r in ipairs(rows) do
        print(string.format("    %-7s %-12s %6s %6s  %s", r[1], r[2], r[3], r[4], r[5]))
    end
end

top("%cpu", "CPU", 10)
top("%mem", "MEMORY", 10)
print("==========================================================")
