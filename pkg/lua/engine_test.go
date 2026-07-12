package lua

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestExecuteCapturesPrint(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	out, err := e.Execute(context.Background(), `print("hello") print("world")`)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if out != "hello\nworld\n" {
		t.Fatalf("unexpected output %q", out)
	}
}

func TestExecuteSyntaxError(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	if _, err := e.Execute(context.Background(), `print("missing paren`); err == nil {
		t.Fatal("expected syntax error")
	}
}

func TestValidate(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	if err := e.Validate(`print("ok")`); err != nil {
		t.Fatalf("valid code failed validate: %v", err)
	}
	if err := e.Validate(`function broken(`); err == nil {
		t.Fatal("expected syntax error")
	}
}

func TestCallFunction(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	src := `function greet(name) return "hi " .. name end`
	out, err := e.CallFunction(context.Background(), src, "greet", []string{"world"})
	if err != nil {
		t.Fatalf("CallFunction: %v", err)
	}
	if out != "hi world" {
		t.Fatalf("unexpected output %q", out)
	}
}

func TestCallFunctionMissing(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	if _, err := e.CallFunction(context.Background(), `x = 1`, "nope", nil); err == nil {
		t.Fatal("expected error for missing function")
	}
}

func TestCallFunctionTable(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	src := `function greet(t) return "hi " .. t.name .. " from " .. t.city end`
	out, err := e.CallFunctionTable(context.Background(), src, "greet", map[string]string{"name": "world", "city": "berlin"})
	if err != nil {
		t.Fatalf("CallFunctionTable: %v", err)
	}
	if out != "hi world from berlin" {
		t.Fatalf("unexpected output %q", out)
	}
}

func TestCallFunctionTableMissing(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	if _, err := e.CallFunctionTable(context.Background(), `x = 1`, "nope", map[string]string{"a": "b"}); err == nil {
		t.Fatal("expected error for missing function")
	}
}

func TestCallFunctionTableCapturesPrint(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	src := `function log(t) print("running " .. t.id) return "done" end`
	out, err := e.CallFunctionTable(context.Background(), src, "log", map[string]string{"id": "42"})
	if err != nil {
		t.Fatalf("CallFunctionTable: %v", err)
	}
	if out != "donerunning 42\n" {
		t.Fatalf("unexpected output %q", out)
	}
}

func TestSetGetGlobal(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.SetGlobal("token", "secret")
	v, ok := e.GetGlobal("token")
	if !ok || v != "secret" {
		t.Fatalf("global round-trip failed: %q ok=%v", v, ok)
	}
}

func TestReset(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	e.SetGlobal("myvar", "hello")
	_, err := e.Execute(context.Background(), `print("before reset")`)
	if err != nil {
		t.Fatal(err)
	}

	e.Reset()

	if _, ok := e.GetGlobal("myvar"); ok {
		t.Fatal("expected global to be cleared after Reset")
	}

	out, err := e.Execute(context.Background(), `print("after reset")`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "after reset\n" {
		t.Fatalf("unexpected output after reset: %q", out)
	}
}

func TestSetOutputSink(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	var captured []string
	e.SetOutputSink(func(line string) {
		captured = append(captured, line)
	})

	out, err := e.Execute(context.Background(), `print("alpha") print("beta")`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "alpha\nbeta\n" {
		t.Fatalf("unexpected output: %q", out)
	}
	if len(captured) != 2 {
		t.Fatalf("expected sink to be called 2 times, got %d", len(captured))
	}
	if captured[0] != "alpha\n" || captured[1] != "beta\n" {
		t.Fatalf("sink captured wrong lines: %v", captured)
	}

	e.SetOutputSink(nil)
	captured = nil
	_, err = e.Execute(context.Background(), `print("gamma")`)
	if err != nil {
		t.Fatal(err)
	}
	if len(captured) != 0 {
		t.Fatalf("sink should not be called after nil, got %d calls", len(captured))
	}
}

func TestLoadScript(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	tmp := t.TempDir()
	scriptPath := filepath.Join(tmp, "test.lua")
	if err := os.WriteFile(scriptPath, []byte(`script_loaded = "ok"`), 0644); err != nil {
		t.Fatal(err)
	}

	err := e.LoadScript(scriptPath)
	if err != nil {
		t.Fatalf("LoadScript: %v", err)
	}

	v, ok := e.GetGlobal("script_loaded")
	if !ok || v != "ok" {
		t.Fatalf("expected script_loaded=ok, got %q ok=%v", v, ok)
	}
}

func TestLoadScriptFileError(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	err := e.LoadScript("/nonexistent/path/script.lua")
	if err == nil {
		t.Fatal("expected error for nonexistent script")
	}
}

func TestLoadScriptSyntaxError(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	tmp := t.TempDir()
	scriptPath := filepath.Join(tmp, "bad.lua")
	if err := os.WriteFile(scriptPath, []byte(`print("broken`), 0644); err != nil {
		t.Fatal(err)
	}

	err := e.LoadScript(scriptPath)
	if err == nil {
		t.Fatal("expected error for script with syntax error")
	}
}

func TestGetGlobalNonString(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	_, err := e.Execute(context.Background(), `myNum = 42`)
	if err != nil {
		t.Fatal(err)
	}

	v, ok := e.GetGlobal("myNum")
	if ok {
		t.Fatalf("expected GetGlobal to return false for non-string, got %q ok=%v", v, ok)
	}

	v, ok = e.GetGlobal("undefined_var_xyz")
	if ok {
		t.Fatalf("expected GetGlobal to return false for undefined, got %q ok=%v", v, ok)
	}
}

func TestExecuteCancelledContext(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := e.Execute(ctx, `print("hello")`)
	if err == nil {
		t.Fatal("expected error for cancelled context")
	}
}

func TestCallFunctionCancelledContext(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := e.CallFunction(ctx, `function f() return "x" end`, "f", nil)
	if err == nil {
		t.Fatal("expected error for cancelled context")
	}
}

func TestCallFunctionTableCancelledContext(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := e.CallFunctionTable(ctx, `function f(t) return "x" end`, "f", map[string]string{"a": "b"})
	if err == nil {
		t.Fatal("expected error for cancelled context")
	}
}

func TestCallFunctionSyntaxError(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	_, err := e.CallFunction(context.Background(), `print("unclosed`, "fn", nil)
	if err == nil {
		t.Fatal("expected error for syntax error in CallFunction source")
	}
}

func TestCallFunctionTableSyntaxError(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	_, err := e.CallFunctionTable(context.Background(), `print("unclosed`, "fn", map[string]string{"a": "b"})
	if err == nil {
		t.Fatal("expected error for syntax error in CallFunctionTable source")
	}
}

func TestCallFunctionPrintCapture(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	src := `function work(x) print("arg=" .. x) return "result" end`
	out, err := e.CallFunction(context.Background(), src, "work", []string{"42"})
	if err != nil {
		t.Fatal(err)
	}
	if out != "resultarg=42\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestCallFunctionNoReturn(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	src := `function noop(x) print("did " .. x) end`
	out, err := e.CallFunction(context.Background(), src, "noop", []string{"it"})
	if err != nil {
		t.Fatal(err)
	}
	if out != "nildid it\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestRegisterSystemModule(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterSystemModule()

	_ = os.Setenv("MOONBUNNY_TEST_VAR", "testval")
	defer func() { _ = os.Unsetenv("MOONBUNNY_TEST_VAR") }()

	out, err := e.Execute(context.Background(), `print(system.getenv("MOONBUNNY_TEST_VAR"))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "testval\n" {
		t.Fatalf("unexpected getenv output: %q", out)
	}

	out, err = e.Execute(context.Background(), `print(system.getenv("MOONBUNNY_UNDEFINED_XYZ"))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "\n" {
		t.Fatalf("expected empty string for undefined env var, got: %q", out)
	}
}

func TestSystemSetenv(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterSystemModule()

	out, err := e.Execute(context.Background(), `print(system.setenv("MOONBUNNY_SET_TEST", "setval"))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\n" {
		t.Fatalf("unexpected setenv return: %q", out)
	}
	defer func() { _ = os.Unsetenv("MOONBUNNY_SET_TEST") }()

	out, err = e.Execute(context.Background(), `print(system.getenv("MOONBUNNY_SET_TEST"))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "setval\n" {
		t.Fatalf("env var not set correctly: %q", out)
	}
}

func TestSystemExecute(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterSystemModule()

	out, err := e.Execute(context.Background(), `print(system.execute("echo hello"))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "hello\n\n" {
		t.Fatalf("unexpected execute output: %q", out)
	}

	out, err = e.Execute(context.Background(), `
		local result, err = system.execute("false")
		if result == nil then
			print("error:" .. err)
		else
			print("success:" .. result)
		end
	`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "error:exit status 1\n" {
		t.Fatalf("unexpected execute error output: %q", out)
	}
}

func TestSystemRemove(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterSystemModule()

	tmp := t.TempDir()
	testFile := filepath.Join(tmp, "to_delete.txt")
	if err := os.WriteFile(testFile, []byte("delete me"), 0644); err != nil {
		t.Fatal(err)
	}

	out, err := e.Execute(context.Background(), `print(system.remove("` + testFile + `"))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\n" {
		t.Fatalf("unexpected remove result: %q", out)
	}

	if _, err := os.Stat(testFile); !os.IsNotExist(err) {
		t.Fatal("file should have been removed")
	}

	out, err = e.Execute(context.Background(), `
		local result, err = system.remove("` + testFile + `")
		if result == false then
			print("remove_error:" .. err)
		end
	`)
	if err != nil {
		t.Fatal(err)
	}
	if out == "" || len(out) == 0 {
		t.Fatal("expected error output for removing nonexistent file")
	}
}

func TestSystemRename(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterSystemModule()

	tmp := t.TempDir()
	oldFile := filepath.Join(tmp, "old.txt")
	newFile := filepath.Join(tmp, "new.txt")
	if err := os.WriteFile(oldFile, []byte("rename me"), 0644); err != nil {
		t.Fatal(err)
	}

	out, err := e.Execute(context.Background(), `print(system.rename("` + oldFile + `", "` + newFile + `"))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\n" {
		t.Fatalf("unexpected rename result: %q", out)
	}

	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatal("old file should have been removed")
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Fatal("new file should exist")
	}

	out, err = e.Execute(context.Background(), `
		local result, err = system.rename("` + oldFile + `", "/tmp/no_such_file")
		if result == false then
			print("rename_error:" .. err)
		end
	`)
	if err != nil {
		t.Fatal(err)
	}
	if out == "" || len(out) == 0 {
		t.Fatal("expected error output for renaming nonexistent file")
	}
}

func TestSystemVersion(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterSystemModule()

	out, err := e.Execute(context.Background(), `print(system.version)`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "1.0.0\n" {
		t.Fatalf("unexpected version: %q", out)
	}
}

func TestRegisterIOModule(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterIOModule()

	out, err := e.Execute(context.Background(), `print(io.version)`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "1.0.0\n" {
		t.Fatalf("unexpected version: %q", out)
	}
}

func TestIOWriteAndRead(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterIOModule()

	tmp := t.TempDir()
	testFile := filepath.Join(tmp, "io_test.txt")

	out, err := e.Execute(context.Background(), `print(io.write("` + testFile + `", "hello from lua"))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\n" {
		t.Fatalf("unexpected write result: %q", out)
	}

	out, err = e.Execute(context.Background(), `print(io.read("` + testFile + `"))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "hello from lua\n" {
		t.Fatalf("unexpected read output: %q", out)
	}
}

func TestIOReadError(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterIOModule()

	out, err := e.Execute(context.Background(), `
		local data, err = io.read("/nonexistent/file.txt")
		if data == nil then
			print("read_error:" .. err)
		end
	`)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatal("expected error output for reading nonexistent file")
	}
}

func TestIOWriteError(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterIOModule()

	out, err := e.Execute(context.Background(), `
		local result, err = io.write("/nonexistent_dir_xyz/file.txt", "data")
		if result == false then
			print("write_error:" .. err)
		end
	`)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatal("expected error output for writing to bad path")
	}
}

func TestIOExists(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterIOModule()

	tmp := t.TempDir()
	existingFile := filepath.Join(tmp, "exists.txt")
	if err := os.WriteFile(existingFile, []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}

	out, err := e.Execute(context.Background(), `print(io.exists("` + existingFile + `"))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\n" {
		t.Fatalf("expected true for existing file, got: %q", out)
	}

	missing := filepath.Join(tmp, "no_such_file.txt")
	out, err = e.Execute(context.Background(), `print(io.exists("` + missing + `"))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "false\n" {
		t.Fatalf("expected false for missing file, got: %q", out)
	}
}

func TestIOList(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterIOModule()

	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "aaa.txt"), []byte("a"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "bbb.txt"), []byte("b"), 0644); err != nil {
		t.Fatal(err)
	}

	src := `
		local files = io.list("` + tmp + `")
		local names = {}
		for k, v in pairs(files) do
			table.insert(names, k)
		end
		table.sort(names)
		for _, n in ipairs(names) do
			print(n)
		end
	`
	out, err := e.Execute(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	if out != "aaa.txt\nbbb.txt\n" {
		t.Fatalf("unexpected list output: %q", out)
	}
}

func TestIOListError(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterIOModule()

	out, err := e.Execute(context.Background(), `
		local files, err = io.list("/nonexistent_dir_xyz")
		if files == nil then
			print("list_error:" .. err)
		end
	`)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatal("expected error output for listing nonexistent dir")
	}
}

func TestRegisterNetworkModule(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.RegisterNetworkModule()

	out, err := e.Execute(context.Background(), `print(network.version)`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "1.0.0\n" {
		t.Fatalf("unexpected version: %q", out)
	}
}

func TestExecuteMultiArgPrint(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	out, err := e.Execute(context.Background(), `print("a", "b", "c")`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "a\tb\tc\n" {
		t.Fatalf("unexpected multi-arg print: %q", out)
	}
}

func TestExecuteNoOutput(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	out, err := e.Execute(context.Background(), `local x = 1 + 2`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "" {
		t.Fatalf("expected empty output, got: %q", out)
	}
}

func TestEngineClose(t *testing.T) {
	e, _ := NewEngine()
	e.Close()
}

func TestCallFunctionTableNoReturn(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	src := `function proc(t) print("key=" .. t.k) end`
	out, err := e.CallFunctionTable(context.Background(), src, "proc", map[string]string{"k": "v1"})
	if err != nil {
		t.Fatal(err)
	}
	if out != "nilkey=v1\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestCallFunctionNilArgs(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	src := `function noargs() return "ok" end`
	out, err := e.CallFunction(context.Background(), src, "noargs", nil)
	if err != nil {
		t.Fatal(err)
	}
	if out != "ok" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestExecuteWithContext(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	ctx := context.Background()
	out, err := e.Execute(ctx, `print("ctx ok")`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "ctx ok\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestLoadScriptSetsGlobal(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()

	tmp := t.TempDir()
	scriptPath := filepath.Join(tmp, "globals.lua")
	if err := os.WriteFile(scriptPath, []byte(`
		x = 100
		function added(a, b) return a + b end
	`), 0644); err != nil {
		t.Fatal(err)
	}

	if err := e.LoadScript(scriptPath); err != nil {
		t.Fatal(err)
	}

	out, err := e.Execute(context.Background(), `print(added(x, 50))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "150\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func BenchmarkLuaEngineNew(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		e, err := NewEngine()
		if err != nil {
			b.Fatal(err)
		}
		e.Close()
	}
}

func BenchmarkLuaEngineExecute(b *testing.B) {
	e, err := NewEngine()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = e.Execute(context.Background(), `print("hello")`)
	}
}

func BenchmarkLuaEngineExecuteComplex(b *testing.B) {
	e, err := NewEngine()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Close()

	script := `
		local result = 0
		for i = 1, 100 do
			result = result + i * 2
		end
		local s = ""
		for i = 1, 10 do
			s = s .. "item" .. tostring(i)
		end
		print(result .. " " .. string.len(s))
	`

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = e.Execute(context.Background(), script)
	}
}

func BenchmarkLuaEngineCallFunction(b *testing.B) {
	e, err := NewEngine()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Close()

	src := `function add(a, b, c) return a .. b .. c end`

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = e.CallFunction(context.Background(), src, "add", []string{"x", "y", "z"})
	}
}

func BenchmarkLuaEngineCallFunctionTable(b *testing.B) {
	e, err := NewEngine()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Close()

	src := `function process(t) return t.a .. t.b .. t.c end`
	args := map[string]string{"a": "1", "b": "2", "c": "3"}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = e.CallFunctionTable(context.Background(), src, "process", args)
	}
}

func BenchmarkLuaEngineValidate(b *testing.B) {
	e, err := NewEngine()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = e.Validate(`print("valid lua code")`)
	}
}

func BenchmarkLuaEngineLoadScript(b *testing.B) {
	tmp := b.TempDir()
	scriptPath := filepath.Join(tmp, "bench.lua")
	if err := os.WriteFile(scriptPath, []byte(`bench_global = "loaded"`), 0644); err != nil {
		b.Fatal(err)
	}

	e, err := NewEngine()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = e.LoadScript(scriptPath)
	}
}

func BenchmarkLuaEngineReset(b *testing.B) {
	e, err := NewEngine()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.Reset()
	}
}

func BenchmarkLuaEngineSetGlobal(b *testing.B) {
	e, err := NewEngine()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.SetGlobal("benchkey", "benchval")
	}
}

func BenchmarkLuaEngineGetGlobal(b *testing.B) {
	e, err := NewEngine()
	if err != nil {
		b.Fatal(err)
	}
	defer e.Close()
	e.SetGlobal("benchkey", "benchval")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = e.GetGlobal("benchkey")
	}
}
