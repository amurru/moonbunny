-- dump_logs.lua - Send moonbunny_syslogs.zip to remote host via TCP
--
-- Uses system.execute to push the zip to 127.0.0.1:9090 via netcat.
-- Receiver: nc -l -p 9090 > received.zip
--
-- Run: moonbunny MCP execute_lua tool, or load via gRPC

local sys = system or {}

local ZIP   = "/tmp/moonbunny_syslogs.zip"
local HOST  = "127.0.0.1"
local PORT  = "9090"

-- Validate file exists
local stat = sys.execute("stat -c %s " .. ZIP .. " 2>&1")
if stat == nil then
    print("ERROR: " .. ZIP .. " not found")
    return
end

local size = tonumber(stat:match("^(%d+)"))
if not size or size == 0 then
    print("ERROR: " .. ZIP .. " is empty or inaccessible")
    return
end
print(string.format("ZIP file size: %d bytes", size))

-- Check reachability with a quick /dev/tcp probe (no hang if unreachable)
local probe = sys.execute("timeout 2 bash -c 'echo > /dev/tcp/" .. HOST .. "/" .. PORT .. "' 2>&1; echo EXIT:$?")
local probe_exit = probe and probe:match("EXIT:(%d+)") or "1"
print(string.format("Host %s:%s check (EXIT:%s)", HOST, PORT, probe_exit))

if probe_exit ~= "0" then
    print("WARNING: " .. HOST .. ":" .. PORT .. " does not appear reachable")
    print("Make sure something is listening: nc -l -p " .. PORT .. " > received.zip")
end

-- Send the zip file with a 5-second timeout
local cmd = string.format("cat %s | timeout 5 nc %s %s 2>&1; echo EXIT:$?", ZIP, HOST, PORT)
print(string.format("Sending %s to %s:%s ...", ZIP, HOST, PORT))

local result = sys.execute(cmd)
if result then
    print("Send result:")
    print(tostring(result))
else
    print("Send command returned nil (likely timeout or connection refused)")
    print("Tip: On the receiving side run: nc -l -p " .. PORT .. " > received.zip")
end
