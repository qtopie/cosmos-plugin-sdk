package pluginsdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrActionNotFound indicates that the requested action is not registered in the dispatcher.
	ErrActionNotFound = errors.New("action not found")
)

// Dispatcher manages action multiplexing, Schema deduction, and runtime dispatching for a plugin.
type Dispatcher struct {
	mu             sync.RWMutex
	invokeHandlers map[string]InvokeHandler
	streamHandlers map[string]StreamHandler
	descriptors    map[string]ToolDescriptor
}

// NewDispatcher creates an initialized Dispatcher instance.
func NewDispatcher() *Dispatcher {
	return &Dispatcher{
		invokeHandlers: make(map[string]InvokeHandler),
		streamHandlers: make(map[string]StreamHandler),
		descriptors:    make(map[string]ToolDescriptor),
	}
}

// RegisterInvoke registers a unary action handler.
// It accepts:
//  1. InvokeHandler: func(ctx context.Context, payload json.RawMessage) (json.RawMessage, error)
//  2. func(ctx context.Context, req Req) (Resp, error) -> automatically wrapped with schema inference
//  3. func(ctx context.Context) (Resp, error) -> parameterless
func (d *Dispatcher) RegisterInvoke(action, description string, handler any) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var (
		invHandler InvokeHandler
		schemaStr  = `{"type":"object","properties":{}}`
	)

	switch h := handler.(type) {
	case InvokeHandler:
		invHandler = h
	case func(context.Context, json.RawMessage) (json.RawMessage, error):
		invHandler = h
	default:
		wrapped, schema, err := wrapTypedHandler(handler)
		if err != nil {
			panic(fmt.Sprintf("pluginsdk: invalid invoke handler for action %q: %v", action, err))
		}
		invHandler = wrapped
		schemaStr = schema
	}

	d.invokeHandlers[action] = invHandler
	d.descriptors[action] = ToolDescriptor{
		Name:        action,
		Description: description,
		InputSchema: schemaStr,
		Kind:        "invoke",
	}
}

// RegisterStream registers a server-side streaming action handler.
func (d *Dispatcher) RegisterStream(action, description string, handler StreamHandler) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.streamHandlers[action] = handler
	d.descriptors[action] = ToolDescriptor{
		Name:        action,
		Description: description,
		InputSchema: `{"type":"object","properties":{}}`,
		Kind:        "stream",
	}
}

// DispatchInvoke executes a registered unary action.
func (d *Dispatcher) DispatchInvoke(ctx context.Context, action string, payload json.RawMessage) (json.RawMessage, error) {
	d.mu.RLock()
	handler, ok := d.invokeHandlers[action]
	d.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrActionNotFound, action)
	}

	return handler(ctx, payload)
}

// DispatchStream executes a registered streaming action.
func (d *Dispatcher) DispatchStream(ctx context.Context, action string, payload json.RawMessage, out ResponseStream) error {
	d.mu.RLock()
	handler, ok := d.streamHandlers[action]
	d.mu.RUnlock()

	if !ok {
		return fmt.Errorf("%w: %q", ErrActionNotFound, action)
	}

	return handler(ctx, payload, out)
}

// Tools returns all tool descriptors registered on this dispatcher.
func (d *Dispatcher) Tools() []ToolDescriptor {
	d.mu.RLock()
	defer d.mu.RUnlock()

	tools := make([]ToolDescriptor, 0, len(d.descriptors))
	for _, desc := range d.descriptors {
		tools = append(tools, desc)
	}

	sort.Slice(tools, func(i, j int) bool {
		return tools[i].Name < tools[j].Name
	})
	return tools
}

// wrapTypedHandler inspects a typed function and wraps it into an InvokeHandler.
func wrapTypedHandler(fn any) (InvokeHandler, string, error) {
	v := reflect.ValueOf(fn)
	if v.Kind() != reflect.Func {
		return nil, "", fmt.Errorf("handler must be a function, got %T", fn)
	}

	t := v.Type()
	if t.NumIn() < 1 || t.In(0) != reflect.TypeOf((*context.Context)(nil)).Elem() {
		return nil, "", fmt.Errorf("first argument of handler must be context.Context")
	}

	if t.NumOut() != 2 || t.Out(1) != reflect.TypeOf((*error)(nil)).Elem() {
		return nil, "", fmt.Errorf("handler must return (Resp, error)")
	}

	if t.NumIn() == 1 {
		schema := `{"type":"object","properties":{}}`
		handler := func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
			res := v.Call([]reflect.Value{reflect.ValueOf(ctx)})
			if errVal := res[1].Interface(); errVal != nil {
				return nil, errVal.(error)
			}
			return json.Marshal(res[0].Interface())
		}
		return handler, schema, nil
	}

	if t.NumIn() == 2 {
		reqType := t.In(1)
		schema := generateJSONSchema(reqType)

		handler := func(ctx context.Context, payload json.RawMessage) (json.RawMessage, error) {
			reqVal := reflect.New(reqType)
			trimmed := strings.TrimSpace(string(payload))
			if len(trimmed) > 0 && trimmed != "{}" && trimmed != "null" {
				if err := json.Unmarshal(payload, reqVal.Interface()); err != nil {
					return nil, fmt.Errorf("invalid arguments: %w", err)
				}
			}

			var inArg reflect.Value
			if reqType.Kind() == reflect.Ptr {
				inArg = reqVal
			} else {
				inArg = reqVal.Elem()
			}

			res := v.Call([]reflect.Value{reflect.ValueOf(ctx), inArg})
			if errVal := res[1].Interface(); errVal != nil {
				return nil, errVal.(error)
			}
			return json.Marshal(res[0].Interface())
		}
		return handler, schema, nil
	}

	return nil, "", fmt.Errorf("unsupported handler signature with %d arguments", t.NumIn())
}
