-- string_utils.lua - String manipulation utilities
-- Demonstrates: string.*, table.insert, pattern matching

-- Split string by delimiter
local function split(str, delimiter)
    local result = {}
    local pattern = string.format("([^%s]+)", delimiter)
    str:gsub(pattern, function(c) table.insert(result, c) end)
    return result
end

-- Trim whitespace
local function trim(str)
    return str:match("^%s*(.-)%s*$")
end

-- Check if string starts with prefix
local function startswith(str, start)
    return str:sub(1, #start) == start
end

-- Check if string ends with suffix
local function endswith(str, ending)
    return ending == "" or str:sub(-#ending) == ending
end

-- Repeat string n times
local function repeat_str(str, n)
    local result = ""
    for i = 1, n do
        result = result .. str
    end
    return result
end

-- URL encode
local function url_encode(str)
    return str:gsub("([^%w%-%.%_%~])", function(c)
        return string.format("%%%02X", string.byte(c))
    end)
end

-- Test utilities
print("String Utilities Test")
print("=====================")

local test_str = "  Hello, MoonBunny World!  "
print("Original: '" .. test_str .. "'")
print("Trimmed: '" .. trim(test_str) .. "'")

local parts = split("one,two,three,four", ",")
print("Split by comma:")
for i, part in ipairs(parts) do
    print("  " .. i .. ": " .. part)
end

print("Starts with '  He': " .. tostring(startswith(test_str, "  He")))
print("Ends with '!  ': " .. tostring(endswith(test_str, "!  ")))

local repeated = repeat_str("ab", 5)
print("Repeat 'ab' 5x: " .. repeated)

local encoded = url_encode("hello world!@#")
print("URL encode: " .. encoded)
