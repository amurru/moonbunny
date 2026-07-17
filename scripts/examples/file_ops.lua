-- file_ops.lua - File system operations
-- Demonstrates: io.write, io.read (moonbunny), line iteration via gmatch,
-- system.remove, and graceful error handling.
--
-- moonbunny replaces the standard Lua io library (io.open / io.lines) with a
-- Go-backed io module (read / write / exists / list) so all filesystem access
-- funnels through a single chokepoint. This port uses that module instead of
-- the removed io.open. Run via the moonbunny/moonpi MCP "execute_lua" tool.

local F   = io or {}
local sys = system or {}

local file_path = "/tmp/moonbunny_test.txt"
local ts        = (os.date and os.date("%s")) or "0"

-- Write file. io.write returns true on success, or (false, err) on failure.
local ok, werr = F.write(file_path, "Hello from MoonBunny!\nTimestamp: " .. ts .. "\n")
if ok then
    print("File written: " .. file_path)
else
    print("Failed to write file: " .. tostring(werr))
    return
end

-- Read file back. io.read returns the full contents, or (nil, err).
local content, rerr = F.read(file_path)
if content then
    print("File contents:")
    print(content)
else
    print("Failed to read file: " .. tostring(rerr))
end

-- Iterate lines. The custom io module has no io.lines, so split io.read output.
print("Lines:")
if content then
    for line in tostring(content):gmatch("[^\r\n]+") do
        print("  - " .. line)
    end
end

-- Cleanup via system.remove (replaces os.remove for the controlled path).
local removed, derr = sys.remove(file_path)
if removed then
    print("File cleaned up")
else
    print("Failed to remove file: " .. tostring(derr))
end
