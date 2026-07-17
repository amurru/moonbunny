-- users.lua - User & account enumeration via moonbunny / moonpi
-- Demonstrates: io.read / io.exists (moonbunny custom io module) for parsing
-- /etc/passwd and /etc/group, plus system.execute for `who`. Includes light
-- security checks: UID 0 accounts, sudo/wheel membership, SSH key counts.
--
-- Run via the moonbunny/moonpi MCP "execute_lua" tool.

local sys = system or {}
local F   = io or {}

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

-- Read an entire file trimmed, or fallback.
local function readText(path, fallback)
    if not F.read then return fallback or "" end
    local out = F.read(path)
    if out == nil then return fallback or "" end
    return (tostring(out):gsub("^%s+", ""):gsub("%s+$", ""))
end

-- Count public-key entries in an authorized_keys file (ssh-/ecdsa-/sk- prefixed).
local function countKeys(path)
    if not (F.exists and F.exists(path)) then return 0 end
    local n = 0
    for line in readText(path, ""):gmatch("[^\r\n]+") do
        local t = line:gsub("^%s+", "")
        if t:match("^ssh%-") or t:match("^ecdsa%-") or t:match("^sk%-") then n = n + 1 end
    end
    return n
end

print("==========================================================")
print("              USERS & ACCOUNTS  (via moonbunny/moonpi)")
print("==========================================================")

local passwd = readText("/etc/passwd", "")
if passwd == "" then
    print("  Cannot read /etc/passwd.")
    print("==========================================================")
    return
end

local human, systemCnt, uidZero = {}, 0, {}
local total = 0
for line in passwd:gmatch("[^\r\n]+") do
    local name, uid, gid, home, shell = line:match("^([^:]+):[^:]*:(%d+):(%d+):[^:]*:([^:]*):([^:]+)$")
    if name then
        total = total + 1
        local uidN = tonumber(uid)
        if uidN == 0 then table.insert(uidZero, name) end
        local isHumanShell = shell:match("sh$") ~= nil
        if uidN >= 1000 and uidN < 65534 and isHumanShell then
            table.insert(human, {
                name = name, uid = uid, shell = shell, home = home,
                keys = countKeys(home .. "/.ssh/authorized_keys"),
            })
        else
            systemCnt = systemCnt + 1
        end
    end
end

-- sudo / wheel group members.
local group = readText("/etc/group", "")
local sudoers = {}
for line in group:gmatch("[^\r\n]+") do
    local gname, members = line:match("^([^:]+):[^:]*:[^:]*:([^:]*)$")
    if gname and (gname == "sudo" or gname == "wheel") and members ~= "" then
        for m in members:gmatch("[^,]+") do table.insert(sudoers, m) end
    end
end

print(string.format("  Total accounts: %d   Human: %d   System: %d", total, #human, systemCnt))
print("----------------------------------------------------------")
print("  Human users with login shells:")
if #human == 0 then
    print("    (none)")
else
    print(string.format("    %-12s %-6s %-18s %-5s %s", "NAME", "UID", "SHELL", "KEYS", "HOME"))
    for _, u in ipairs(human) do
        print(string.format("    %-12s %-6s %-18s %-5s %s", u.name, u.uid, u.shell, u.keys, u.home))
    end
end
print("----------------------------------------------------------")
print("  UID 0 (root-equivalent): " .. (#uidZero > 0 and table.concat(uidZero, ", ") or "(none)"))
if #uidZero > 1 then print("  ! WARNING: multiple UID 0 accounts present") end
print("----------------------------------------------------------")
print("  sudo / wheel members: " .. (#sudoers > 0 and table.concat(sudoers, ", ") or "(none)"))
print("----------------------------------------------------------")
print("  Currently logged in (who):")
local who = sh("who") or ""
if who == "" then
    print("    (no one logged in)")
else
    for line in who:gmatch("[^\r\n]+") do print("    " .. line) end
end
print("==========================================================")
