package lua

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

	lua "github.com/yuin/gopher-lua"
)

// Engine wraps a single gopher-lua LState.
//
// The VM is shared across calls, so all mutating operations take a lock. Output
// emitted via Lua's print() is captured into an internal buffer instead of
// going to os.Stdout, so callers can return it. Scripts that spawn child
// processes (os.execute / the system module) still inherit real file
// descriptors; that is intentional for a full-system-access security tool.
type Engine struct {
	L      *lua.LState
	mu     sync.Mutex
	output *bytes.Buffer
	sink   func(string)
}

// SetOutputSink installs a callback invoked for each captured output line
// (in addition to the internal buffer). Pass nil to remove it. The callback is
// called synchronously from within the VM under the engine lock, so it must not
// block. Used by streaming execution (gRPC ExecuteStream).
func (e *Engine) SetOutputSink(fn func(string)) {
	e.mu.Lock()
	e.sink = fn
	e.mu.Unlock()
}

func NewEngine() (*Engine, error) {
	L := lua.NewState()
	L.OpenLibs()

	e := &Engine{
		L:      L,
		output: &bytes.Buffer{},
	}
	e.installPrintCapture()

	return e, nil
}

// installPrintCapture overrides the global print so output is collected in the
// engine buffer rather than written to os.Stdout.
func (e *Engine) installPrintCapture() {
	printFn := func(L *lua.LState) int {
		top := L.GetTop()
		parts := make([]string, 0, top)
		for i := 1; i <= top; i++ {
			parts = append(parts, L.Get(i).String())
		}
		// No lock here: print only fires during DoString/PCall, which already
		// run under e.mu (see Execute / CallFunction). Taking it again would
		// self-deadlock since sync.Mutex is not reentrant.
		line := strings.Join(parts, "\t") + "\n"
		e.output.WriteString(line)
		if e.sink != nil {
			e.sink(line)
		}
		return 0
	}
	e.L.SetGlobal("print", e.L.NewFunction(printFn))
}

func (e *Engine) Close() {
	e.L.Close()
}

func (e *Engine) Reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.L != nil {
		e.L.Close()
	}
	e.L = lua.NewState()
	e.L.OpenLibs()
	e.output.Reset()
	e.installPrintCapture()
}

func (e *Engine) RegisterSystemModule() {
	mod := e.L.SetFuncs(e.L.NewTable(), map[string]lua.LGFunction{
		"getenv":  getenv,
		"setenv":  setenv,
		"execute": executeCommand,
		"remove":  removeFile,
		"rename":  renameFile,
	})

	e.L.SetField(mod, "version", lua.LString("1.0.0"))
	e.L.SetGlobal("system", mod)
}

func (e *Engine) RegisterIOModule() {
	mod := e.L.SetFuncs(e.L.NewTable(), map[string]lua.LGFunction{
		"read":   readFile,
		"write":  writeFile,
		"exists": fileExists,
		"list":   listFiles,
	})

	e.L.SetField(mod, "version", lua.LString("1.0.0"))
	e.L.SetGlobal("io", mod)
}

func (e *Engine) RegisterNetworkModule() {
	mod := e.L.SetFuncs(e.L.NewTable(), map[string]lua.LGFunction{
		"get":        httpGet,
		"post":       httpPost,
		"dns_lookup": dnsLookup,
	})

	e.L.SetField(mod, "version", lua.LString("1.0.0"))
	e.L.SetGlobal("network", mod)
}

// LoadScript evaluates a Lua file in the VM.
func (e *Engine) LoadScript(path string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.output.Reset()
	return e.L.DoFile(path)
}

// Validate compiles a Lua source string without executing it. Returns an error
// if the source has syntax errors.
func (e *Engine) Validate(code string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.L.LoadString(code)
	return err
}

// Execute runs an arbitrary Lua source string and returns any captured output.
// The context is checked before and after execution; if cancelled, an error is
// returned immediately. For long-running Lua scripts, the context can also be
// used with a timeout.
func (e *Engine) Execute(ctx context.Context, code string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("execution cancelled: %w", err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.output.Reset()
	e.L.SetContext(ctx)
	restore := applyDropGlobals(e.L, EnforcementFromContext(ctx).dropGlobals())
	defer restore()

	err := e.L.DoString(code)
	e.L.RemoveContext()
	out := e.output.String()
	e.output.Reset()
	return out, err
}

func (e *Engine) CallFunction(ctx context.Context, source, functionName string, args []string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("execution cancelled: %w", err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.output.Reset()
	defer e.output.Reset()
	e.L.SetContext(ctx)
	restore := applyDropGlobals(e.L, EnforcementFromContext(ctx).dropGlobals())
	defer restore()
	defer e.L.RemoveContext()

	if err := e.L.DoString(source); err != nil {
		return e.output.String(), err
	}

	fn := e.L.GetGlobal(functionName)
	if fn == lua.LNil {
		return "", fmt.Errorf("function %q not found", functionName)
	}

	e.L.Push(fn)
	for _, arg := range args {
		e.L.Push(lua.LString(arg))
	}

	if err := e.L.PCall(len(args), 1, nil); err != nil {
		return e.output.String(), err
	}

	var ret string
	if e.L.GetTop() > 0 {
		ret = e.L.Get(-1).String()
		e.L.Pop(1)
	}

	return ret + e.output.String(), nil
}

func (e *Engine) CallFunctionTable(ctx context.Context, source, functionName string, args map[string]string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("execution cancelled: %w", err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.output.Reset()
	defer e.output.Reset()
	e.L.SetContext(ctx)
	restore := applyDropGlobals(e.L, EnforcementFromContext(ctx).dropGlobals())
	defer restore()
	defer e.L.RemoveContext()

	if err := e.L.DoString(source); err != nil {
		return e.output.String(), err
	}

	fn := e.L.GetGlobal(functionName)
	if fn == lua.LNil {
		return "", fmt.Errorf("function %q not found", functionName)
	}

	tbl := e.L.NewTable()
	for k, v := range args {
		e.L.SetField(tbl, k, lua.LString(v))
	}

	e.L.Push(fn)
	e.L.Push(tbl)

	if err := e.L.PCall(1, 1, nil); err != nil {
		return e.output.String(), err
	}

	var ret string
	if e.L.GetTop() > 0 {
		ret = e.L.Get(-1).String()
		e.L.Pop(1)
	}

	return ret + e.output.String(), nil
}

func getenv(L *lua.LState) int {
	varName := L.CheckString(1)
	value := os.Getenv(varName)
	L.Push(lua.LString(value))
	return 1
}

func setenv(L *lua.LState) int {
	varName := L.CheckString(1)
	value := L.CheckString(2)
	_ = os.Setenv(varName, value)
	L.Push(lua.LTrue)
	return 1
}

func executeCommand(L *lua.LState) int {
	cmd := L.CheckString(1)
	ctx := L.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	output, err := exec.CommandContext(ctx, "sh", "-c", cmd).CombinedOutput()
	if err != nil {
		L.Push(lua.LNil)
		L.Push(lua.LString(err.Error()))
		return 2
	}
	L.Push(lua.LString(string(output)))
	return 1
}

func removeFile(L *lua.LState) int {
	chargeFileOps(L)
	path := L.CheckString(1)
	checkFS(L, path)
	err := os.Remove(path)
	if err != nil {
		L.Push(lua.LFalse)
		L.Push(lua.LString(err.Error()))
		return 2
	}
	L.Push(lua.LTrue)
	return 1
}

func renameFile(L *lua.LState) int {
	chargeFileOps(L)
	oldPath := L.CheckString(1)
	newPath := L.CheckString(2)
	checkFS(L, oldPath)
	checkFS(L, newPath)
	err := os.Rename(oldPath, newPath)
	if err != nil {
		L.Push(lua.LFalse)
		L.Push(lua.LString(err.Error()))
		return 2
	}
	L.Push(lua.LTrue)
	return 1
}

func readFile(L *lua.LState) int {
	chargeFileOps(L)
	path := L.CheckString(1)
	checkFS(L, path)
	data, err := os.ReadFile(path)
	if err != nil {
		L.Push(lua.LNil)
		L.Push(lua.LString(err.Error()))
		return 2
	}
	L.Push(lua.LString(string(data)))
	return 1
}

func writeFile(L *lua.LState) int {
	chargeFileOps(L)
	path := L.CheckString(1)
	content := L.CheckString(2)
	checkFS(L, path)
	err := os.WriteFile(path, []byte(content), 0644)
	if err != nil {
		L.Push(lua.LFalse)
		L.Push(lua.LString(err.Error()))
		return 2
	}
	L.Push(lua.LTrue)
	return 1
}

func fileExists(L *lua.LState) int {
	chargeFileOps(L)
	path := L.CheckString(1)
	checkFS(L, path)
	_, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			L.Push(lua.LFalse)
			return 1
		}
		L.Push(lua.LNil)
		L.Push(lua.LString(err.Error()))
		return 2
	}
	L.Push(lua.LTrue)
	return 1
}

func listFiles(L *lua.LState) int {
	chargeFileOps(L)
	path := L.CheckString(1)
	checkFS(L, path)
	entries, err := os.ReadDir(path)
	if err != nil {
		L.Push(lua.LNil)
		L.Push(lua.LString(err.Error()))
		return 2
	}

	table := L.NewTable()
	for _, entry := range entries {
		L.SetField(table, entry.Name(), lua.LString(entry.Name()))
	}

	L.Push(table)
	return 1
}

func httpGet(L *lua.LState) int {
	chargeNetOps(L)
	checkNet(L)
	url := L.CheckString(1)
	cmd := exec.Command("curl", "-s", url)
	output, err := cmd.CombinedOutput()
	if err != nil {
		L.Push(lua.LNil)
		L.Push(lua.LString(err.Error()))
		return 2
	}
	L.Push(lua.LString(string(output)))
	return 1
}

func httpPost(L *lua.LState) int {
	chargeNetOps(L)
	checkNet(L)
	url := L.CheckString(1)
	data := L.CheckString(2)
	cmd := exec.Command("curl", "-s", "-X", "POST", "-d", data, url)
	output, err := cmd.CombinedOutput()
	if err != nil {
		L.Push(lua.LNil)
		L.Push(lua.LString(err.Error()))
		return 2
	}
	L.Push(lua.LString(string(output)))
	return 1
}

func dnsLookup(L *lua.LState) int {
	chargeNetOps(L)
	checkNet(L)
	hostname := L.CheckString(1)
	cmd := exec.Command("nslookup", hostname)
	output, err := cmd.CombinedOutput()
	if err != nil {
		L.Push(lua.LNil)
		L.Push(lua.LString(err.Error()))
		return 2
	}
	L.Push(lua.LString(string(output)))
	return 1
}

func (e *Engine) SetGlobal(name string, value string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.L.SetGlobal(name, lua.LString(value))
}

func (e *Engine) GetGlobal(name string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	value := e.L.GetGlobal(name)
	if value == lua.LNil {
		return "", false
	}
	strValue, ok := value.(lua.LString)
	if !ok {
		return "", false
	}
	return string(strValue), true
}
