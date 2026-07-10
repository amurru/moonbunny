# Lua Scripts Guide

Moonbunny embeds the [gopher-lua](https://github.com/yuin/gopher-lua) VM
providing **full system access** through three built-in modules: `system`,
`io`, and `network`.

!!! warning "Security"
    Lua scripts have unrestricted system access. Only load and run scripts
    you trust. See the [Security Guide](../security.md) for details.

## Built-in Modules

### system Module

Shell command execution and environment variable access.

#### `system.execute(command)`

Execute a shell command and return its output.

```lua
-- Run a command
local out = system.execute("whoami")
print("User: " .. out)

-- With pipes
local files = system.execute("ls -la /tmp | wc -l")
print("Files in /tmp: " .. files)

-- Error handling
local result = system.execute("ls /nonexistent")
if result == nil then
    print("Command failed!")
end
```

Returns the command's combined stdout/stderr as a string, or `nil` on error.

#### `system.getenv(name)`

Get the value of an environment variable.

```lua
local path = system.getenv("PATH")
print("PATH: " .. path)

local home = system.getenv("HOME")
print("Home: " .. home)
```

Returns the value as a string, or an empty string if the variable is not set.

#### `system.setenv(name, value)`

Set an environment variable.

```lua
system.setenv("MY_VAR", "hello")
print(system.getenv("MY_VAR"))  -- prints "hello"
```

No return value. Errors are silently ignored.

### io Module

File and filesystem operations.

#### `io.read(path)`

Read the entire contents of a file.

```lua
local content = io.read("/etc/hostname")
print("Hostname: " .. content)

-- Binary files
local data = io.read("/path/to/binary.bin")
```

Returns the file contents as a string, or `nil` on error.

#### `io.write(path, content)`

Write content to a file (overwrites existing).

```lua
io.write("/tmp/output.txt", "Hello from moonbunny!")

-- Append to a file (read-modify-write)
local existing = io.read("/tmp/log.txt") or ""
io.write("/tmp/log.txt", existing .. "new line\n")
```

No return value.

#### `io.remove(path)`

Delete a file.

```lua
local ok = io.remove("/tmp/tempfile.txt")
if not ok then
    print("Failed to remove file")
end
```

Returns `true` on success, `false` on failure.

#### `io.rename(old, new)`

Rename or move a file.

```lua
local ok = io.rename("/tmp/old.txt", "/tmp/new.txt")
if not ok then
    print("Rename failed")
end
```

Returns `true` on success, `false` on failure.

### network Module

HTTP requests.

#### `network.get(url)`

Perform an HTTP GET request.

```lua
-- Fetch a web page
local resp = network.get("https://api.example.com/data")
if resp then
    print("Status: " .. resp.status)
    print("Body: " .. resp.body)
else
    print("Request failed")
end
```

Returns a table with `status` (integer) and `body` (string) on success, or
`nil` on error.

#### `network.serve(port, handler)`

Start a simple HTTP server (blocking).

```lua
-- Start a simple HTTP server
network.serve(8080, function(request)
    print("Got request: " .. request.method .. " " .. request.path)

    -- Return a response
    return {
        status = 200,
        headers = { ["Content-Type"] = "text/plain" },
        body = "Hello from moonbunny!"
    }
end)
```

The handler function receives a `request` table with `method`, `path`,
`headers`, and `body` fields, and should return a response table with
`status`, `headers`, and `body` fields.

## Script Lifecycle

### Loading Scripts

Via gRPC:

```bash
grpcurl -plaintext -d '{
    "name": "my_script",
    "source": "function greet(name) return \"hi \" .. name end"
}' localhost:50051 moonbunny.ScriptService/LoadScript
```

From file:

```bash
# Load a .lua file
cat my_script.lua | grpcurl -plaintext -d @ \
  localhost:50051 moonbunny.ScriptService/LoadScript
```

### Executing Scripts

Inline execution:

```bash
curl -s -X POST http://localhost:50052/ \
  -d '{"method":"tools/call","params":{"source":"print(os.date())"}}'
```

Named function:

```bash
grpcurl -plaintext -d '{
    "script_name": "my_script",
    "function_name": "greet",
    "args": ["world"]
}' localhost:50051 moonbunny.ExecutionService/Execute
```

### Listing Scripts

```bash
grpcurl -plaintext localhost:50051 moonbunny.ScriptService/ListScripts
```

### Unloading

```bash
grpcurl -plaintext -d '{"name": "my_script"}' \
  localhost:50051 moonbunny.ScriptService/UnloadScript
```

## Examples

### System Inventory

```lua
-- Collect system information
local info = {
    hostname = io.read("/etc/hostname"),
    user = system.execute("whoami"),
    os = system.execute("uname -a"),
    disks = system.execute("df -h"),
    memory = system.execute("free -h"),
    processes = system.execute("ps aux --sort=-%mem | head -10")
}

for k, v in pairs(info) do
    print(k .. ":")
    print(v)
    print("---")
end
```

### File Monitor

```lua
function watch_file(path, interval_seconds)
    local last_content = ""

    while true do
        local content = io.read(path)
        if content and content ~= last_content then
            print("File changed!")
            print(content)
            last_content = content
        end

        -- Sleep using a busy-wait loop
        local start = os.clock()
        while os.clock() - start < interval_seconds do end
    end
end

-- Watch /var/log/syslog every 5 seconds
-- watch_file("/var/log/syslog", 5)
```

### HTTP Health Check

```lua
-- Register as a tool via the execution API
function health_check(url)
    local resp = network.get(url)
    if resp and resp.status == 200 then
        return "OK: " .. url
    else
        return "FAIL: " .. url .. " (" .. tostring(resp.status) .. ")"
    end
end

-- Call from MCP:
-- {"method":"tools/call","params":{"source":"print(health_check(\"https://example.com\"))"}}
```

## Best Practices

1. **Use `pcall`** for error handling in production scripts:

    ```lua
    local ok, result = pcall(system.execute, "dangerous_command")
    if not ok then
        print("Caught error: " .. result)
    end
    ```

2. **Set timeouts** via config (`lua.timeout_seconds`) for long-running scripts
3. **Clean up temporary files** using `io.remove`
4. **Prefer named functions** over inline source for reusable scripts
5. **Validate scripts** with `ScriptService.Validate` before loading
