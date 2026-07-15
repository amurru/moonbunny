-- os_info.lua - Comprehensive OS information gathering via moonbunny
-- Demonstrates: system.execute, system.getenv, io.read (moonbunny), os.*, string
--
-- Run via the moonbunny MCP "execute_lua" tool, or:
--   ./moonbunny then gRPC ExecuteScript, or load through the MCP JSON-RPC API.

local sys = system or {}
local F   = io or {}

-- Run a shell command (sh -c) and return trimmed output, or fallback on failure.
local function sh(cmd, fallback)
    if not sys.execute then return fallback or "n/a" end
    local out = sys.execute(cmd)
    if out == nil then return fallback or "n/a" end
    return (tostring(out):gsub("^%s+", ""):gsub("%s+$", ""))
end

-- Read an entire file (trimmed), or fallback.
local function readText(path, fallback)
    if not F.read then return fallback or "n/a" end
    local out = F.read(path)
    if out == nil then return fallback or "n/a" end
    return (tostring(out):gsub("^%s+", ""):gsub("%s+$", ""))
end

-- Extract the numeric value for a key from /proc-style files.
-- Handles both "Key: 123" (meminfo) and "Key 123" (stat) spacing.
local function procValue(path, key)
    local c = readText(path, "")
    if c == "" then return nil end
    return c:match(key .. ":?%s+(%d+)")
end

-- Convert kilobytes to a human-readable string.
local function kbHuman(kb)
    kb = tonumber(kb)
    if not kb then return "n/a" end
    if kb >= 1048576 then return string.format("%.2f GB", kb / 1048576) end
    if kb >= 1024    then return string.format("%.2f MB", kb / 1024)    end
    return string.format("%d KB", kb)
end

-- --- Gather raw data -------------------------------------------------------
local username = sys.getenv and (sys.getenv("USER") or "") or ""
if username == "" then username = sh("whoami", "n/a") end

local osrelease = readText("/etc/os-release", "")
local pretty    = osrelease:match('PRETTY_NAME="([^"]+)"')
                 or osrelease:match('NAME="([^"]+)"')
                 or osrelease:match("NAME=([^%s\n]+)")
                 or "n/a"

local upSecs = tonumber((readText("/proc/uptime", ""):match("^(%d+%.?%d*)")))
local upStr  = "n/a"
if upSecs then
    local d = math.floor(upSecs / 86400)
    local h = math.floor((upSecs % 86400) / 3600)
    local m = math.floor((upSecs % 3600) / 60)
    upStr = string.format("%dd %dh %dm", d, h, m)
end

local btime    = procValue("/proc/stat", "btime")
local bootDate = btime and os.date("%Y-%m-%d %H:%M:%S", tonumber(btime)) or "n/a"

local cpuModel = (sh("grep -m1 'model name' /proc/cpuinfo", ""):match(":%s*(.+)$"))
                 or "n/a"

local memTotal  = procValue("/proc/meminfo", "MemTotal")
local memFree   = procValue("/proc/meminfo", "MemFree")
local memAvail  = procValue("/proc/meminfo", "MemAvailable")
local swapTotal = procValue("/proc/meminfo", "SwapTotal")

-- --- Render report ---------------------------------------------------------
local line = "----------------------------------------------------------"
print("==========================================================")
print("                OPERATING SYSTEM INFORMATION")
print("==========================================================")
print(string.format("  %-16s: %s", "Timestamp",       os.date("%Y-%m-%d %H:%M:%S")))
print(string.format("  %-16s: %s", "Hostname",        sh("hostname", "n/a")))
print(string.format("  %-16s: %s", "Username",        username))
print(string.format("  %-16s: %s", "UID / GID",       sh("id", "n/a")))
print(string.format("  %-16s: %s", "Home Directory",  sys.getenv and sys.getenv("HOME") or "n/a"))
print(string.format("  %-16s: %s", "Shell",           sys.getenv and sys.getenv("SHELL") or "n/a"))
print(line)
print(string.format("  %-16s: %s", "OS Release",      pretty))
print(string.format("  %-16s: %s", "OS Type($OSTYPE)",sys.getenv and sys.getenv("OSTYPE") or "n/a"))
print(string.format("  %-16s: %s", "Kernel",          sh("uname -r", "n/a")))
print(string.format("  %-16s: %s", "Architecture",    sh("uname -m", "n/a")))
print(string.format("  %-16s: %s", "CPU Model",       cpuModel))
print(string.format("  %-16s: %s", "CPU Cores",       sh("nproc", "n/a")))
print(line)
print(string.format("  %-16s: %s", "Uptime",          upStr))
print(string.format("  %-16s: %s", "Boot Time",       bootDate))
print(string.format("  %-16s: %s", "Load Average",    readText("/proc/loadavg", "n/a")))
print(line)
print(string.format("  %-16s: %s", "Memory Total",    kbHuman(memTotal)))
print(string.format("  %-16s: %s", "Memory Free",     kbHuman(memFree)))
print(string.format("  %-16s: %s", "Memory Avail.",   kbHuman(memAvail)))
print(string.format("  %-16s: %s", "Swap Total",      kbHuman(swapTotal)))
print(line)
print(string.format("  %-16s: %s", "Root Filesystem", sh("df -h / | tail -1", "n/a")))
print("==========================================================")
