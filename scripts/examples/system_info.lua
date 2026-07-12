-- system_info.lua - Basic system information gathering
-- Demonstrates: system.getenv, system.execute, os.*, string.format

local sys = system or {}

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
