package workbench

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestDebugAdapterRunner is the fixture DAP adapter. The host starts the
// copied test binary with the manifest's -test.run argument and the fixture
// workspace as its working directory. It only speaks DAP; Core owns every
// protocol decision.
func TestDebugAdapterRunner(t *testing.T) {
	if _, err := os.Stat("debug.marker"); err != nil {
		t.Skip("not the debug adapter fixture workspace")
	}
	if mode, _ := os.ReadFile("debug.marker"); string(mode) == "exit" {
		os.Exit(0)
	}
	workspace, err := os.Getwd()
	if err != nil {
		os.Exit(2)
	}
	os.Exit(serveFixtureAdapter(os.Stdin, os.Stdout, workspace, nil))
}

// serveFixtureAdapter speaks the fixture DAP over any byte stream, so the same
// adapter answers over a process's stdio and over a TCP connection. It returns
// the exit code the stdio runner reports, and 0 when the peer disconnects.
// In silent mode it observes initialize but sends no replies.
func serveFixtureAdapter(input io.Reader, output io.Writer, workspace string, silentInitialize func()) int {
	return serveFixtureAdapterWithHooks(input, output, workspace, silentInitialize, nil)
}

func serveFixtureAdapterWithAttach(input io.Reader, output io.Writer, workspace string, attach func(json.RawMessage) error) int {
	return serveFixtureAdapterWithHooks(input, output, workspace, nil, attach)
}
func serveFixtureAdapterWithHooks(input io.Reader, output io.Writer, workspace string, silentInitialize func(), attach func(json.RawMessage) error) int {
	source := filepath.Join(workspace, "tests", "debug_source.go")
	callee := filepath.Join(workspace, "tests", "debug_callee.go")
	_, calleeErr := os.Stat(callee)
	hasCallee := calleeErr == nil
	steppedIn := false
	reader := bufio.NewReader(input)
	seq := 1
	boxValue := "Box(1)"
	texts := [2]string{"null", `"old"`}
	// held answers setVariable only when an evaluation of "release" arrives,
	// like a slow adapter. It counts the writes and the variables requests.
	held, heldWrites, variablesRequests := "1", 0, 0
	var heldResponse map[string]any
	write := func(value map[string]any) {
		value["seq"] = seq
		seq++
		body, err := json.Marshal(value)
		if err != nil {
			panic(err)
		}
		if _, err := fmt.Fprintf(output, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			// The peer is gone; the read below ends the loop.
			return
		}
	}
	event := func(name string, body any) {
		write(map[string]any{"type": "event", "event": name, "body": body})
	}
	for {
		length := -1
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return 0
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if key, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(key, "Content-Length") {
				length, err = strconv.Atoi(strings.TrimSpace(value))
				if err != nil {
					return 4
				}
			}
		}
		if length < 0 || length > 1<<20 {
			return 5
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader, body); err != nil {
			return 6
		}
		var request struct {
			Seq     int             `json:"seq"`
			Type    string          `json:"type"`
			Command string          `json:"command"`
			Body    json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			return 7
		}
		if request.Type != "request" {
			continue
		}
		if silentInitialize != nil {
			if request.Command == "initialize" {
				silentInitialize()
			}
			continue
		}
		respond := func(result any) {
			write(map[string]any{"type": "response", "request_seq": request.Seq, "success": true, "command": request.Command, "body": result})
		}
		switch request.Command {
		case "attach":
			if attach != nil {
				if err := attach(request.Body); err != nil {
					write(map[string]any{"type": "response", "request_seq": request.Seq, "success": false, "command": request.Command, "message": err.Error()})
					continue
				}
			}
			respond(map[string]any{})
			if attach != nil {
				event("stopped", map[string]any{"reason": "breakpoint", "threadId": 7})
			}
		case "initialize":
			respond(map[string]any{
				"supportsConfigurationDoneRequest":      true,
				"supportsSetVariable":                   true,
				"supportsDisassembleRequest":            true,
				"supportsSteppingGranularity":           true,
				"supportsReadMemoryRequest":             true,
				"supportsSingleThreadExecutionRequests": true,
				"supportsInstructionBreakpoints":        true,
				"exceptionBreakpointFilters": []any{
					map[string]any{"filter": "uncaught", "label": "Uncaught Exceptions", "default": true},
					map[string]any{"filter": "caught", "label": "Caught Exceptions", "default": false},
				},
			})
			event("initialized", map[string]any{})
		case "launch", "configurationDone", "disconnect", "terminate":
			respond(map[string]any{})
			if request.Command == "launch" {
				event("stopped", map[string]any{"reason": "breakpoint", "threadId": 7})
			}
			if request.Command == "disconnect" {
				return 0
			}
		case "setInstructionBreakpoints":
			var arguments struct {
				Breakpoints []any `json:"breakpoints"`
			}
			_ = json.Unmarshal(request.Body, &arguments)
			verified := make([]any, len(arguments.Breakpoints))
			for index := range verified {
				verified[index] = map[string]any{"verified": true}
			}
			respond(map[string]any{"breakpoints": verified})
		case "setBreakpoints":
			respond(map[string]any{"breakpoints": []any{map[string]any{"verified": true, "line": 3}}})
		case "stackTrace":
			if steppedIn && hasCallee {
				respond(map[string]any{"stackFrames": []any{
					map[string]any{"id": 3, "name": "formatGreeting", "line": 2, "column": 5, "source": map[string]any{"path": callee}, "instructionPointerReference": "0x1040"},
					map[string]any{"id": 1, "name": "main", "line": 3, "column": 1, "source": map[string]any{"path": source}, "instructionPointerReference": "0x1000"},
				}})
				continue
			}
			respond(map[string]any{"stackFrames": []any{
				map[string]any{"id": 1, "name": "main", "line": 3, "column": 1, "source": map[string]any{"path": source}, "instructionPointerReference": "0x1000"},
				map[string]any{"id": 2, "name": "worker", "line": 8, "column": 2, "source": map[string]any{"path": source}},
			}})
		case "scopes":
			respond(map[string]any{"scopes": []any{
				map[string]any{"name": "Locals", "variablesReference": 100, "namedVariables": 3, "presentationHint": "locals"},
				map[string]any{"name": "Globals", "variablesReference": 101, "expensive": true},
			}})
		case "variables":
			var arguments struct {
				Reference int    `json:"variablesReference"`
				Filter    string `json:"filter"`
				Start     int    `json:"start"`
				Count     int    `json:"count"`
			}
			_ = json.Unmarshal(request.Body, &arguments)
			variablesRequests++
			switch arguments.Reference {
			case 340:
				respond(map[string]any{"variables": []any{map[string]any{"name": "held", "value": held, "type": "int", "evaluateName": "held", "variablesReference": 0}}})
			case 330:
				respond(map[string]any{"variables": []any{
					map[string]any{"name": "pair", "value": "Pair", "type": "Pair", "variablesReference": 331, "presentationHint": map[string]any{"lazy": true}},
					map[string]any{"name": "scalar", "value": "Pair", "type": "Pair", "variablesReference": 333, "presentationHint": map[string]any{"lazy": true}},
				}})
			case 331:
				respond(map[string]any{"variables": []any{map[string]any{"name": "inner", "value": "Box", "type": "Box", "variablesReference": 311}}})
			case 333:
				respond(map[string]any{"variables": []any{map[string]any{"name": "inner", "value": "7", "type": "int", "variablesReference": 0}}})
			case 323:
				respond(map[string]any{"variables": []any{
					map[string]any{"name": "qualified", "type": "java.lang.String[]", "value": "String[2]", "variablesReference": 322, "indexedVariables": 2},
					map[string]any{"name": "grid", "type": "java.lang.String[][]", "value": "String[1][]", "variablesReference": 324, "indexedVariables": 1},
				}})
			case 322:
				respond(map[string]any{"variables": []any{
					map[string]any{"name": "0", "value": `"prior"`, "type": "java.lang.String", "evaluateName": "qualified[0]", "variablesReference": 0},
					map[string]any{"name": "1", "value": "null", "evaluateName": "qualified[1]", "variablesReference": 0},
				}})
			case 324:
				respond(map[string]any{"variables": []any{map[string]any{"name": "0", "value": "String[1]", "type": "java.lang.String[]", "evaluateName": "grid[0]", "variablesReference": 325, "indexedVariables": 1}}})
			case 100:
				respond(map[string]any{"variables": []any{
					map[string]any{"name": "count", "value": "1", "type": "int", "evaluateName": "count", "variablesReference": 0},
					map[string]any{"name": "items", "value": "List(250)", "type": "List", "variablesReference": 200, "indexedVariables": 250},
					map[string]any{"name": "label", "value": "\"x\"", "type": "string", "variablesReference": 0},
				}})
			case 321:
				rows := make([]any, 0, len(texts))
				for i, text := range texts {
					typ := "String"
					if text == "null" {
						typ = "null"
					}
					rows = append(rows, map[string]any{"name": strconv.Itoa(i), "value": text, "type": typ, "evaluateName": fmt.Sprintf("texts[%d]", i), "variablesReference": 0})
				}
				respond(map[string]any{"variables": rows})
			case 320:
				respond(map[string]any{"variables": []any{
					map[string]any{"name": "0", "value": boxValue, "type": "Box", "evaluateName": "boxes[0]", "variablesReference": 311},
					map[string]any{"name": "1", "value": "null", "evaluateName": "boxes[1]", "variablesReference": 0},
				}})
			case 316:
				respond(map[string]any{"variables": []any{
					map[string]any{"name": "paths", "type": "String[]", "value": "paths", "variablesReference": 317, "indexedVariables": 1},
					map[string]any{"name": "boxes", "type": "Box[]", "value": "boxes", "variablesReference": 318, "indexedVariables": 250},
					map[string]any{"name": "mixed", "type": "Object[]", "value": "mixed", "variablesReference": 319, "indexedVariables": 1},
				}})
			case 317, 319:
				expr := "paths[0]"
				if arguments.Reference == 319 {
					expr = "mixed[0]"
				}
				respond(map[string]any{"variables": []any{map[string]any{"name": "0", "value": "prior", "type": "String", "evaluateName": expr, "variablesReference": 0}}})
			case 318:
				var rows []any
				for i := arguments.Start; i < arguments.Start+arguments.Count && i < 250; i++ {
					rows = append(rows, map[string]any{"name": strconv.Itoa(i), "type": "Box", "value": "Box", "variablesReference": 311})
				}
				respond(map[string]any{"variables": rows})
			case 312:
				// No child counts and no slice support, like a large object.
				if arguments.Count != 0 || arguments.Start != 0 || arguments.Filter != "" {
					write(map[string]any{"type": "response", "request_seq": request.Seq, "command": request.Command, "success": false, "message": "unexpected slice"})
					continue
				}
				fields := make([]any, 5000)
				for i := range fields {
					fields[i] = map[string]any{"name": strconv.Itoa(i), "value": "0", "evaluateName": fmt.Sprintf("os[%d]", i), "variablesReference": 0}
				}
				respond(map[string]any{"variables": fields})
			case 313:
				respond(map[string]any{"variables": []any{
					map[string]any{"name": "outer", "value": "Box", "variablesReference": 314},
					map[string]any{"name": "lazy", "value": "Box", "variablesReference": 315, "presentationHint": map[string]any{"lazy": true}},
				}})
			case 314:
				respond(map[string]any{"variables": []any{map[string]any{"name": "inner", "value": "Box", "variablesReference": 311}}})
			case 315:
				respond(map[string]any{"variables": []any{
					map[string]any{"name": "0", "value": "1", "evaluateName": "xs.get(0)"},
					map[string]any{"name": "1", "value": "2", "evaluateName": "xs.get(1)"},
				}})
			case 310, 311:
				if arguments.Count != 0 || arguments.Start != 0 || arguments.Filter != "" {
					write(map[string]any{"type": "response", "request_seq": request.Seq, "command": request.Command, "success": false, "message": "object does not support slices"})
					continue
				}
				if arguments.Reference == 310 {
					respond(map[string]any{"variables": []any{map[string]any{"name": "", "value": "Box(8)", "variablesReference": 311}}})
				} else {
					respond(map[string]any{"variables": []any{map[string]any{"name": "size", "value": "8", "variablesReference": 0}}})
				}
			case 309:
				respond(map[string]any{"variables": []any{map[string]any{"name": "item", "value": "Box", "type": "Box", "variablesReference": 310, "presentationHint": map[string]any{"lazy": true}}}})
			case 200:
				variables := []any{}
				for index := arguments.Start; index < arguments.Start+arguments.Count && index < 250; index++ {
					variables = append(variables, map[string]any{"name": fmt.Sprintf("[%d]", index), "value": strconv.Itoa(index * 2), "variablesReference": 0})
				}
				respond(map[string]any{"variables": variables})
			default:
				respond(map[string]any{"variables": []any{}})
			}
		case "setVariable":
			var arguments struct {
				Reference int    `json:"variablesReference"`
				Name      string `json:"name"`
				Value     string `json:"value"`
			}
			_ = json.Unmarshal(request.Body, &arguments)
			if arguments.Reference == 340 {
				heldWrites++
				held = arguments.Value
				heldResponse = map[string]any{"type": "response", "request_seq": request.Seq, "success": true, "command": request.Command, "body": map[string]any{"value": held, "type": "int"}}
				continue
			}
			if arguments.Reference == 320 {
				write(map[string]any{"type": "response", "request_seq": request.Seq, "command": request.Command, "success": false, "message": "object text unsupported"})
				continue
			}
			respond(map[string]any{"value": arguments.Value, "type": "int"})
		case "disassemble":
			var arguments struct {
				Offset int `json:"instructionOffset"`
				Count  int `json:"instructionCount"`
			}
			_ = json.Unmarshal(request.Body, &arguments)
			instructions := []any{}
			for index := 0; index < arguments.Count; index++ {
				instructions = append(instructions, map[string]any{
					"address":     fmt.Sprintf("0x%x", 0x1000+4*(arguments.Offset+index)),
					"instruction": "nop",
				})
			}
			respond(map[string]any{"instructions": instructions})
		case "setExceptionBreakpoints":
			respond(map[string]any{})
		case "threads":
			respond(map[string]any{"threads": []any{
				map[string]any{"id": 7, "name": "main"},
				map[string]any{"id": 8, "name": "worker"},
			}})
		case "readMemory":
			var arguments struct {
				Reference string `json:"memoryReference"`
				Offset    int64  `json:"offset"`
				Count     int    `json:"count"`
			}
			_ = json.Unmarshal(request.Body, &arguments)
			if arguments.Reference == "0x1000" && arguments.Offset == 0 {
				// The instruction pointer: four readable bytes, then two that are not.
				respond(map[string]any{
					"address":         "0x1000",
					"unreadableBytes": 2,
					"data":            base64.StdEncoding.EncodeToString([]byte{0x48, 0x8b, 0x05, 0x10}),
				})
				continue
			}
			// Any other numeric address reads as bytes that are the low byte of their address.
			start, err := strconv.ParseUint(strings.TrimPrefix(arguments.Reference, "0x"), 16, 64)
			if err != nil {
				write(map[string]any{"type": "response", "request_seq": request.Seq, "success": false,
					"command": request.Command, "message": "unknown memory reference"})
				continue
			}
			start = uint64(int64(start) + arguments.Offset)
			data := make([]byte, arguments.Count)
			for index := range data {
				data[index] = byte(start + uint64(index))
			}
			respond(map[string]any{
				"address": fmt.Sprintf("0x%x", start),
				"data":    base64.StdEncoding.EncodeToString(data),
			})
		case "next", "stepIn", "stepOut":
			var arguments struct {
				Granularity string `json:"granularity"`
			}
			_ = json.Unmarshal(request.Body, &arguments)
			if arguments.Granularity != "" && arguments.Granularity != "instruction" {
				// Only the adapter default and the disassembly view's instruction
				// granularity are expected.
				write(map[string]any{"type": "response", "request_seq": request.Seq, "success": false,
					"command": request.Command, "message": "unexpected stepping granularity"})
				continue
			}
			respond(map[string]any{})
			if hasCallee {
				switch request.Command {
				case "stepIn":
					steppedIn = true
				case "stepOut":
					steppedIn = false
				}
			}
			if arguments.Granularity == "instruction" {
				event("output", map[string]any{"category": "console", "output": "stepped instruction\n"})
			} else {
				event("output", map[string]any{"category": "console", "output": "stepped statement: " + request.Command + "\n"})
			}
			event("stopped", map[string]any{"reason": "step", "threadId": 7})
		case "evaluate":
			var arguments struct {
				Expression string `json:"expression"`
			}
			_ = json.Unmarshal(request.Body, &arguments)
			switch arguments.Expression {
			case "texts[0] = replacement":
				texts[0] = `"ready"`
			case `texts[1] = "a" + "b"`:
				texts[1] = `"ab"`
			case "boxes[0] = new Box(3)":
				boxValue = "Box(3)"
			}
			switch arguments.Expression {
			case "release":
				if heldResponse != nil {
					write(heldResponse)
					heldResponse = nil
				}
			case "heldWrites", "variablesRequests":
				count := heldWrites
				if arguments.Expression == "variablesRequests" {
					count = variablesRequests
				}
				respond(map[string]any{"result": strconv.Itoa(count), "type": "int", "variablesReference": 0})
				continue
			}
			if arguments.Expression == "missing" || arguments.Expression == "items.set(0, missing)" {
				write(map[string]any{"type": "response", "request_seq": request.Seq, "success": false,
					"command": request.Command, "message": "cannot evaluate"})
				continue
			}
			respond(map[string]any{"result": "42", "type": "int", "variablesReference": 0})
		case "continue", "pause":
			var arguments struct {
				ThreadID     int  `json:"threadId"`
				SingleThread bool `json:"singleThread"`
			}
			_ = json.Unmarshal(request.Body, &arguments)
			thread := 7
			if arguments.SingleThread {
				thread = arguments.ThreadID
			}
			if request.Command == "continue" {
				respond(map[string]any{"allThreadsContinued": !arguments.SingleThread})
				event("continued", map[string]any{"threadId": thread, "allThreadsContinued": !arguments.SingleThread})
			} else {
				respond(map[string]any{})
				event("stopped", map[string]any{"reason": "pause", "threadId": thread})
			}
		default:
			respond(map[string]any{})
		}
	}
}
