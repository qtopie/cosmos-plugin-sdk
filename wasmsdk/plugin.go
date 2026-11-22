//go:build wasip1 || wasm

// Package sdk provides helper conventions for writing cosmos-star WASM plugins.
package wasmsdk

import (
	"encoding/json"
	"fmt"
	"sync"
	"unsafe"
)

var (
	memMu      sync.Mutex
	memoryKeep = make(map[uint32][]byte)
)

// Malloc allocates a guest buffer of size bytes and keeps it pinned until Free is called.
// Guest modules importing sdk should export wasm `malloc` delegating to Malloc.
func Malloc(size uint32) uint32 {
	if size == 0 {
		return 0
	}
	buf := make([]byte, size)
	ptr := uint32(uintptr(unsafe.Pointer(&buf[0])))
	memMu.Lock()
	memoryKeep[ptr] = buf
	memMu.Unlock()
	return ptr
}

// Free releases a guest buffer previously allocated via Malloc.
// Guest modules importing sdk should export wasm `free` delegating to Free.
func Free(ptr uint32) {
	if ptr == 0 {
		return
	}
	memMu.Lock()
	delete(memoryKeep, ptr)
	memMu.Unlock()
}

// PackBytes allocates guest memory for data, copies data into it, and returns packed (ptr<<32 | len).
func PackBytes(data []byte) uint64 {
	if len(data) == 0 {
		return 0
	}
	ptr := Malloc(uint32(len(data)))
	if ptr == 0 {
		return 0
	}
	memMu.Lock()
	buf := memoryKeep[ptr]
	memMu.Unlock()
	copy(buf, data)
	return PackPtrLen(ptr, uint32(len(data)))
}

// ReadBytes copies length bytes from guest linear memory starting at ptr.
func ReadBytes(ptr, length uint32) []byte {
	if ptr == 0 || length == 0 {
		return nil
	}
	src := unsafe.Slice((*byte)(unsafe.Pointer(uintptr(ptr))), length)
	out := make([]byte, length)
	copy(out, src)
	return out
}

// Log delegates to cosmos.host.cosmos_log.
// Level: 0=Debug, 1=Info, 2=Warn, 3=Error
func Log(level int, msg string) {
	if len(msg) == 0 {
		return
	}
	ptr := unsafe.Pointer(unsafe.StringData(msg))
	cosmosLog(uint32(level), uint32(uintptr(ptr)), uint32(len(msg)))
}

//go:wasmimport cosmos.host cosmos_log
func cosmosLog(level uint32, ptr uint32, length uint32)

// EmitEvent publishes an event payload via cosmos.host.cosmos_emit_event.
func EmitEvent(payload []byte) {
	if len(payload) == 0 {
		return
	}
	ptr := unsafe.Pointer(&payload[0])
	cosmosEmitEvent(uint32(uintptr(ptr)), uint32(len(payload)))
}

//go:wasmimport cosmos.host cosmos_emit_event
func cosmosEmitEvent(ptr uint32, length uint32)

//go:wasmimport cosmos.host cosmos_http_request
func cosmosHTTPRequest(reqPtr uint32, reqLen uint32) uint64

//go:wasmimport cosmos.host cosmos_secret_get
func cosmosSecretGet(keyPtr uint32, keyLen uint32) uint64

//go:wasmimport cosmos.host cosmos_secret_set
func cosmosSecretSet(keyPtr uint32, keyLen uint32, valPtr uint32, valLen uint32) uint32

//go:wasmimport cosmos.host cosmos_ws_connect
func cosmosWSConnect(reqPtr uint32, reqLen uint32) uint64

//go:wasmimport cosmos.host cosmos_ws_send
func cosmosWSSend(reqPtr uint32, reqLen uint32) uint64

//go:wasmimport cosmos.host cosmos_ws_status
func cosmosWSStatus(reqPtr uint32, reqLen uint32) uint64

//go:wasmimport cosmos.host cosmos_ws_close
func cosmosWSClose(reqPtr uint32, reqLen uint32) uint64

// HTTPRequestPayload defines parameters for cosmos.host.cosmos_http_request.
type HTTPRequestPayload struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// HTTPResponsePayload represents the JSON response from cosmos.host.cosmos_http_request.
type HTTPResponsePayload struct {
	StatusCode int               `json:"status_code"`
	Headers    map[string]string `json:"headers,omitempty"`
	SetCookies []string          `json:"set_cookies,omitempty"`
	Body       string            `json:"body"`
	Error      string            `json:"error,omitempty"`
}

// WSConnectPayload defines parameters for cosmos.host.cosmos_ws_connect.
type WSConnectPayload struct {
	URL            string            `json:"url"`
	Headers        map[string]string `json:"headers,omitempty"`
	CallbackExport string            `json:"callback_export"`
	TickExport     string            `json:"tick_export,omitempty"`
	TickIntervalMs int64             `json:"tick_interval_ms,omitempty"`
}

// WSSendPayload defines parameters for cosmos.host.cosmos_ws_send.
type WSSendPayload struct {
	ConnID   string `json:"conn_id"`
	IsBinary bool   `json:"is_binary,omitempty"`
	Data     string `json:"data,omitempty"`
	DataB64  string `json:"data_b64,omitempty"`
}

// WSStatusPayload defines parameters for cosmos.host.cosmos_ws_status.
type WSStatusPayload struct {
	ConnID string `json:"conn_id"`
}

// WSClosePayload defines parameters for cosmos.host.cosmos_ws_close.
type WSClosePayload struct {
	ConnID string `json:"conn_id"`
	Code   int    `json:"code,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// WSResponsePayload represents the JSON response from cosmos_ws_* host calls.
type WSResponsePayload struct {
	OK        bool   `json:"ok"`
	ConnID    string `json:"conn_id,omitempty"`
	Connected bool   `json:"connected,omitempty"`
	Error     string `json:"error,omitempty"`
}

// WSCallbackEvent is delivered to callback_export and tick_export functions.
type WSCallbackEvent struct {
	Type     string `json:"type"`
	ConnID   string `json:"conn_id"`
	IsBinary bool   `json:"is_binary,omitempty"`
	Data     string `json:"data,omitempty"`
	DataB64  string `json:"data_b64,omitempty"`
	Error    string `json:"error,omitempty"`
}

func callHostJSON(hostFn func(uint32, uint32) uint64, req any, resp any) error {
	reqBytes, err := json.Marshal(req)
	if err != nil {
		return err
	}
	var reqPtr uint32
	if len(reqBytes) > 0 {
		reqPtr = uint32(uintptr(unsafe.Pointer(&reqBytes[0])))
	}
	packed := hostFn(reqPtr, uint32(len(reqBytes)))
	outPtr, outLen := UnpackPtrLen(packed)
	if outPtr == 0 || outLen == 0 {
		return fmt.Errorf("cosmos.host returned empty response")
	}
	defer Free(outPtr)

	outBytes := ReadBytes(outPtr, outLen)
	return json.Unmarshal(outBytes, resp)
}

// HTTPRequest performs a sandboxed HTTP request through cosmos.host.
func HTTPRequest(req HTTPRequestPayload) (HTTPResponsePayload, error) {
	var resp HTTPResponsePayload
	err := callHostJSON(cosmosHTTPRequest, req, &resp)
	return resp, err
}

// SecretGet reads a secret value via cosmos.host.cosmos_secret_get.
func SecretGet(key string) (string, bool) {
	if len(key) == 0 {
		return "", false
	}
	kPtr := uint32(uintptr(unsafe.Pointer(unsafe.StringData(key))))
	packed := cosmosSecretGet(kPtr, uint32(len(key)))
	outPtr, outLen := UnpackPtrLen(packed)
	if outPtr == 0 {
		return "", false
	}
	defer Free(outPtr)
	if outLen == 0 {
		return "", true
	}
	return string(ReadBytes(outPtr, outLen)), true
}

// SecretSet writes a secret value via cosmos.host.cosmos_secret_set.
func SecretSet(key, val string) error {
	if len(key) == 0 {
		return fmt.Errorf("secret key cannot be empty")
	}
	kPtr := uint32(uintptr(unsafe.Pointer(unsafe.StringData(key))))
	var vPtr uint32
	if len(val) > 0 {
		vPtr = uint32(uintptr(unsafe.Pointer(unsafe.StringData(val))))
	}
	if code := cosmosSecretSet(kPtr, uint32(len(key)), vPtr, uint32(len(val))); code != 0 {
		return fmt.Errorf("cosmos_secret_set denied or failed (code=%d)", code)
	}
	return nil
}

// WSConnect opens a host-managed WebSocket connection bound to guest callbacks.
func WSConnect(req WSConnectPayload) (WSResponsePayload, error) {
	var resp WSResponsePayload
	err := callHostJSON(cosmosWSConnect, req, &resp)
	return resp, err
}

// WSSend writes a text or binary WebSocket frame to a managed connection.
func WSSend(req WSSendPayload) (WSResponsePayload, error) {
	var resp WSResponsePayload
	err := callHostJSON(cosmosWSSend, req, &resp)
	return resp, err
}

// WSStatus queries whether a managed WebSocket connection is active.
func WSStatus(connID string) (WSResponsePayload, error) {
	var resp WSResponsePayload
	err := callHostJSON(cosmosWSStatus, WSStatusPayload{ConnID: connID}, &resp)
	return resp, err
}

// WSClose closes a managed WebSocket connection cleanly.
func WSClose(req WSClosePayload) (WSResponsePayload, error) {
	var resp WSResponsePayload
	err := callHostJSON(cosmosWSClose, req, &resp)
	return resp, err
}

// PackPtrLen packs memory pointer and length into a uint64 return value for export functions.
func PackPtrLen(ptr, length uint32) uint64 {
	return (uint64(ptr) << 32) | uint64(length)
}

// UnpackPtrLen unpacks pointer and length from a packed uint64 value.
func UnpackPtrLen(val uint64) (ptr, length uint32) {
	return uint32(val >> 32), uint32(val & 0xffffffff)
}
