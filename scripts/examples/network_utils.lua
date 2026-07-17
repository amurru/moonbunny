-- network_utils.lua - Network utilities
-- Demonstrates: system.execute (exit-code capture), network.get, network.dns_lookup,
-- string parsing, and graceful fallbacks.
--
-- moonbunny replaces the standard io library, so io.popen is unavailable. Shell
-- access goes through system.execute and HTTP/DNS through the network module.
-- Run via the moonbunny/moonpi MCP "execute_lua" tool.

local sys = system or {}
local N   = network or {}

-- Trim leading/trailing whitespace.
local function trim(s)
    return (tostring(s):gsub("^%s+", ""):gsub("%s+$", ""))
end

-- Run a command via system.execute; return trimmed stdout, or fallback on failure.
local function sh(cmd, fallback)
    if not sys.execute then return fallback end
    local out = sys.execute(cmd .. " 2>/dev/null")
    if out == nil then return fallback end
    return trim(out)
end

-- Return a command's exit code (0-255) or nil, via a parsed sentinel.
local function rc(cmd)
    if not sys.execute then return nil end
    local out = sys.execute(cmd .. ' >/dev/null 2>&1; printf "RC%d" "$?"')
    if not out then return nil end
    local code = out:match("RC(%d+)$")
    return code and tonumber(code) or nil
end

-- Check host reachability via ping (exit 0 = reachable).
local function ping_host(host)
    return rc(string.format("ping -c 1 -W 2 %s", host)) == 0
end

-- Get the host's public IP via the network module; fall back to curl.
local function get_public_ip()
    if N.get then
        local body = N.get("https://ifconfig.me")
        if body and body ~= "" then return trim(body) end
    end
    return sh("curl -s ifconfig.me", "unknown")
end

-- Resolve a domain. Prefer network.dns_lookup (parsed); fall back to dig.
local function dns_lookup(domain)
    if N.dns_lookup then
        local out = N.dns_lookup(domain)
        -- nslookup prints answers as "Address: <ip>"; take the last one.
        local last
        for addr in tostring(out):gmatch("Address:%s+([%d%.:a-fA-F]+)") do
            last = addr
        end
        if last then return last end
    end
    return sh(string.format("dig +short %s | head -1", domain), "unknown")
end

-- HTTP GET via the network module; fall back to curl.
local function http_get(url)
    if N.get then
        local body = N.get(url)
        if body ~= nil then return body end
    end
    return sh(string.format("curl -s %s", url), nil)
end

print("Network Utilities Test")
print("======================")

local test_domain = "example.com"
local ip = dns_lookup(test_domain)
print(string.format("DNS %s -> %s", test_domain, ip))

local reachable = ping_host("8.8.8.8")
print(string.format("Google DNS reachable: %s", tostring(reachable)))

local public_ip = get_public_ip()
print(string.format("Public IP: %s", public_ip))

local html = http_get("http://ipinfo.io/ip")
if html and html ~= "" then
    print(string.format("External IP check: %s", trim(html)))
end
