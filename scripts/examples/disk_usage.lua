-- disk_usage.lua - Disk & filesystem enumeration via moonbunny / moonpi
-- Demonstrates: system.execute (stdout + exit-code capture), awk-reformatted
-- parsing of `df` into tables, lsblk block-device listing, and graceful
-- fallback to /proc/partitions when lsblk is absent.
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

print("==========================================================")
print("              DISK USAGE  (via moonbunny/moonpi)")
print("==========================================================")

if rc("command -v df") ~= 0 then
    print("  'df' is not available on this host.")
    print("==========================================================")
    return
end

-- Mounted filesystems (df -hP: POSIX layout, one line per filesystem).
local fs = parseSep(sh(
    "df -hP 2>/dev/null | awk 'NR>1{print $1\"" .. SEP .. "\"$2\"" .. SEP .. "\"$3\"" .. SEP
    .. "\"$4\"" .. SEP .. "\"$5\"" .. SEP .. "\"$6}'"), 6)
print(string.format("  Mounted filesystems (%d):", #fs))
print(string.format("    %-22s %6s %6s %6s %5s  %s", "FILESYSTEM", "SIZE", "USED", "AVAIL", "USE%", "MOUNT"))
for _, r in ipairs(fs) do
    print(string.format("    %-22s %6s %6s %6s %5s  %s", r[1], r[2], r[3], r[4], r[5], r[6]))
end

-- Inode usage (df -iP: columns FS, Inodes, IUsed, IFree, IUse%, Mounted-on).
local ino = parseSep(sh(
    "df -iP 2>/dev/null | awk 'NR>1{print $1\"" .. SEP .. "\"$2\"" .. SEP .. "\"$5\"" .. SEP
    .. "\"$6}'"), 4)
print("----------------------------------------------------------")
print(string.format("  Inode usage (%d):", #ino))
print(string.format("    %-22s %10s %6s  %s", "FILESYSTEM", "INODES", "IUSE%", "MOUNT"))
for _, r in ipairs(ino) do
    print(string.format("    %-22s %10s %6s  %s", r[1], r[2], r[3], r[4]))
end

-- Largest top-level directories (capped to common paths to stay fast).
print("----------------------------------------------------------")
print("  Largest directories:")
local du = sh("du -sh /home /var /usr /opt /tmp /root /srv /boot 2>/dev/null | sort -rh")
if not du or du == "" then
    print("    (no data)")
else
    for line in du:gmatch("[^\r\n]+") do print("    " .. line) end
end

-- Block devices (lsblk, falling back to /proc/partitions).
print("----------------------------------------------------------")
print("  Block devices:")
if rc("command -v lsblk") ~= 0 then
    print("    (lsblk not available; showing /proc/partitions)")
    local pp = sh("cat /proc/partitions 2>/dev/null")
    if pp and pp ~= "" then
        for line in pp:gmatch("[^\r\n]+") do print("    " .. line) end
    else
        print("    (no data)")
    end
else
    local lb = sh("lsblk -n -o NAME,SIZE,TYPE,MOUNTPOINT 2>/dev/null")
    if not lb or lb == "" then
        print("    (none)")
    else
        for line in lb:gmatch("[^\r\n]+") do print("    " .. line) end
    end
end
print("==========================================================")
