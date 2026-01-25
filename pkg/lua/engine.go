package lua

import (
	"os"
	"os/exec"

	"github.com/yuin/gopher-lua"
)

type Engine struct {
	L *lua.LState
}

func NewEngine() (*Engine, error) {
	L := lua.NewState()
	L.OpenLibs()

	return &Engine{L: L}, nil
}

func (e *Engine) Close() {
	e.L.Close()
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

func (e *Engine) LoadScript(path string) error {
	return e.L.DoFile(path)
}

func (e *Engine) Execute(code string) (string, error) {
	if err := e.L.DoString(code); err != nil {
		return "", err
	}
	return "", nil
}

func (e *Engine) CallFunction(scriptName, functionName string, args []string) (string, error) {
	if err := e.L.DoString(scriptName); err != nil {
		return "", err
	}

	fn := e.L.GetGlobal(functionName)
	if fn == lua.LNil {
		return "", nil
	}

	e.L.Push(fn)

	for _, arg := range args {
		e.L.Push(lua.LString(arg))
	}

	if err := e.L.PCall(len(args), lua.MultRet, nil); err != nil {
		return "", err
	}

	if e.L.GetTop() > 0 {
		result := e.L.CheckString(1)
		return result, nil
	}

	return "", nil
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
	os.Setenv(varName, value)
	L.Push(lua.LTrue)
	return 1
}

func executeCommand(L *lua.LState) int {
	cmd := L.CheckString(1)
	output, err := exec.Command("sh", "-c", cmd).CombinedOutput()
	if err != nil {
		L.Push(lua.LNil)
		L.Push(lua.LString(err.Error()))
		return 2
	}
	L.Push(lua.LString(string(output)))
	return 1
}

func removeFile(L *lua.LState) int {
	path := L.CheckString(1)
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
	oldPath := L.CheckString(1)
	newPath := L.CheckString(2)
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
	path := L.CheckString(1)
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
	path := L.CheckString(1)
	content := L.CheckString(2)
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
	path := L.CheckString(1)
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
	path := L.CheckString(1)
	entries, err := os.ReadDir(path)
	if err != nil {
		L.Push(lua.LNil)
		L.Push(lua.LString(err.Error()))
		return 2
	}

	table := L.NewTable()
	for i, entry := range entries {
		L.SetField(table, entry.Name(), lua.LString(entry.Name()))
		i++
	}

	L.Push(table)
	return 1
}

func httpGet(L *lua.LState) int {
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
	e.L.SetGlobal(name, lua.LString(value))
}

func (e *Engine) GetGlobal(name string) (string, bool) {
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
