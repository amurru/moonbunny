-- file_ops.lua - File system operations
-- Demonstrates: io.open, io.read, io.write, io.lines, os.remove

local file_path = "/tmp/moonbunny_test.txt"

-- Write file
local f = io.open(file_path, "w")
if f then
    f:write("Hello from MoonBunny!\n")
    f:write("Timestamp: " .. (os.date and os.date("%s") or "0") .. "\n")
    f:close()
    print("File written: " .. file_path)
else
    print("Failed to write file")
    return
end

-- Read file
f = io.open(file_path, "r")
if f then
    local content = f:read("*a")
    f:close()
    print("File contents:")
    print(content)
end

-- List lines
print("Lines:")
for line in io.lines(file_path) do
    print("  - " .. line)
end

-- Cleanup
os.remove(file_path)
print("File cleaned up")
