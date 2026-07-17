-- docker_containers.lua - List Docker containers via moonbunny / moonpi
-- Demonstrates: system.execute (stdout + exit-code capture), string parsing,
-- and graceful fallbacks for missing docker or daemon-permission errors.
--
-- Run via the moonbunny/moonpi MCP "execute_lua" tool.

local sys = system or {}
local SEP = "|||"  -- field separator for docker --format output

-- Run a command, return combined stdout+stderr trimmed, or nil.
local function sh(cmd)
    if not sys.execute then return nil end
    local out = sys.execute(cmd .. " 2>&1")
    if out == nil then return nil end
    return (tostring(out):gsub("^%s+", ""):gsub("%s+$", ""))
end

-- Return a command's exit code (0-255) or nil.
-- Real output is discarded; the code is emitted via a sentinel we then parse.
local function rc(cmd)
    if not sys.execute then return nil end
    local out = sys.execute(cmd .. " >/dev/null 2>&1; printf 'RC%d' \"$?\"")
    if not out then return nil end
    local code = out:match("RC(%d+)$")
    return code and tonumber(code) or nil
end

-- Parse `docker ps [--extra]` output into a list of container tables.
local function containers(extra)
    extra = extra or ""
    local fmt = "'{{.ID}}"..SEP.."{{.Names}}"..SEP.."{{.Image}}"..SEP.."{{.Status}}"..SEP.."{{.Ports}}'"
    local out = sh("docker ps " .. extra .. " --format " .. fmt)
    local rows = {}
    if not out or out == "" then return rows end
    local pat = "([^|]+)"..SEP.."([^|]+)"..SEP.."([^|]+)"..SEP.."([^|]+)"..SEP.."(.*)"
    for line in out:gmatch("[^\r\n]+") do
        local id, name, image, status, ports = line:match(pat)
        if id then
            table.insert(rows, {
                id = id, name = name, image = image, status = status,
                ports = (ports or ""):gsub("%s+$", ""),
            })
        end
    end
    return rows
end

local function printRows(rows)
    if #rows == 0 then print("  (none)"); return end
    for _, c in ipairs(rows) do
        print(string.format("  - %-12s %-22s %s", c.id, c.name, c.status))
        print(string.format("    image: %s", c.image))
        if c.ports and c.ports ~= "" then
            print(string.format("    ports: %s", c.ports))
        end
    end
end

print("==========================================================")
print("              DOCKER CONTAINERS  (via moonbunny/moonpi)")
print("==========================================================")

-- 1. Is docker installed?
local dver = sh("docker --version")
if (not dver or dver == "" or rc("command -v docker") ~= 0) then
    print("  Docker is not installed on this host.")
    print("==========================================================")
    return
end
print("  " .. dver)

-- 2. Can the VM user reach the docker daemon?
if rc("docker ps") ~= 0 then
    print("\n  ! Cannot reach the docker daemon (the VM user likely is")
    print("    not in the 'docker' group, or dockerd is not running).")
    print("  Output: " .. (sh("docker ps") or "(empty)"))
    print("==========================================================")
    return
end

-- 3. Gather and render containers.
local running    = containers("")
local all        = containers("-a")
local stoppedCnt = #all - #running

print(string.format("\n  Running: %d   Stopped: %d   Total: %d", #running, stoppedCnt, #all))
print("----------------------------------------------------------")
print("  RUNNING:")
printRows(running)
if stoppedCnt > 0 then
    print("----------------------------------------------------------")
    print("  STOPPED:")
    local stoppedRows = {}
    for _, c in ipairs(all) do
        local s = c.status:lower()
        if s:match("exited") or s:match("created") then table.insert(stoppedRows, c) end
    end
    printRows(stoppedRows)
end
print("==========================================================")
