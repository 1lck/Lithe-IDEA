package core

/*
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include "lithe_core.h"

extern size_t goLitheDocumentRead(uintptr_t identity, size_t offset, uint8_t *buffer, size_t capacity);

static size_t lithe_go_document_read(size_t offset, uint8_t *buffer, size_t capacity, void *context) {
    return goLitheDocumentRead((uintptr_t)context, offset, buffer, capacity);
}

static char *lithe_go_execute_chunked(const char *request, size_t length, uintptr_t identity) {
    return lithe_core_execute_chunked_document_json(request, length, lithe_go_document_read, (void *)identity);
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime/cgo"
	"unsafe"
)

// EditorTextSource reads an immutable native snapshot into Core's bounded buffer.
// The callback is borrowed synchronously and must not retain the supplied buffer.
type EditorTextSource interface {
	Len() int
	ReadAt(offset int, buffer []byte) int
}

// FindEditorTextChunks searches a large document without flattening its native rope.
// Core owns matching, navigation, limits and rejection of bulk replacement.
func (c *Client) FindEditorTextChunks(ctx context.Context, source EditorTextSource, input EditorFindRequest) (EditorFindResult, error) {
	var result EditorFindResult
	if err := ctx.Err(); err != nil {
		return result, err
	}
	id := fmt.Sprintf("desktop-%d", nextCoreOperation.Add(1))
	request, err := json.Marshal(requestEnvelope{OperationID: id, Command: "editor.find", Payload: input, Origin: requestOriginOf(ctx)})
	if err != nil {
		return result, err
	}
	stop := watchCancellation(ctx, id)
	defer stop()
	handle := cgo.NewHandle(source)
	defer handle.Delete()
	cRequest := C.CString(string(request))
	defer C.free(unsafe.Pointer(cRequest))
	response := C.lithe_go_execute_chunked(cRequest, C.size_t(source.Len()), C.uintptr_t(handle))
	var data []byte
	if response != nil {
		defer C.lithe_core_free_string(response)
		data = C.GoBytes(unsafe.Pointer(response), C.int(C.strlen(response)))
	}
	err = decodeResponse(ctx, "editor.find", data, &result)
	return result, err
}

// MarkdownStatsChunks streams an immutable native document snapshot into Core's
// markdown.stats scanner without flattening the rope into one contiguous string.
func (c *Client) MarkdownStatsChunks(ctx context.Context, source EditorTextSource) (MarkdownStats, error) {
	var result MarkdownStats
	if err := ctx.Err(); err != nil {
		return result, err
	}
	id := fmt.Sprintf("desktop-%d", nextCoreOperation.Add(1))
	request, err := json.Marshal(requestEnvelope{OperationID: id, Command: "markdown.stats", Payload: struct{}{}, Origin: requestOriginOf(ctx)})
	if err != nil {
		return result, err
	}
	stop := watchCancellation(ctx, id)
	defer stop()
	handle := cgo.NewHandle(source)
	defer handle.Delete()
	cRequest := C.CString(string(request))
	defer C.free(unsafe.Pointer(cRequest))
	response := C.lithe_go_execute_chunked(cRequest, C.size_t(source.Len()), C.uintptr_t(handle))
	var data []byte
	if response != nil {
		defer C.lithe_core_free_string(response)
		data = C.GoBytes(unsafe.Pointer(response), C.int(C.strlen(response)))
	}
	err = decodeResponse(ctx, "markdown.stats", data, &result)
	return result, err
}

//export goLitheDocumentRead
func goLitheDocumentRead(identity C.uintptr_t, offset C.size_t, buffer *C.uint8_t, capacity C.size_t) (read C.size_t) {
	// A native adapter panic must never unwind through Rust. Core reports a failed
	// read to the request's existing error boundary; the panic is recorded here.
	defer func() {
		if recovered := recover(); recovered != nil {
			currentLogWatch.Load().report("core:document-reader", recovered)
			read = 0
		}
	}()
	source := cgo.Handle(identity).Value().(EditorTextSource)
	if offset > C.size_t(source.Len()) || capacity > C.size_t(source.Len())-offset || capacity > 8<<20 || buffer == nil {
		return 0
	}
	return C.size_t(source.ReadAt(int(offset), unsafe.Slice((*byte)(unsafe.Pointer(buffer)), int(capacity))))
}
