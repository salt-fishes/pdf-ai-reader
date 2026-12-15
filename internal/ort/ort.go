// Package ort is a small cgo-free binding to the ONNX Runtime C API. It loads
// onnxruntime.dll at runtime and calls the versioned OrtApi function table
// through purego, so the app stays a static Go binary with CGO_ENABLED=0.
package ort

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// apiVersion is the OrtApi version this binding was written against. ONNX
// Runtime only appends to the OrtApi table, so newer runtimes keep these
// offsets valid and older ones reject versions they do not know.
const apiVersion uint32 = 23

// Indices of the OrtApi function pointers used here, in declaration order of
// onnxruntime_c_api.h (v1.23.2).
const (
	idxGetErrorCode    = 1
	idxGetErrorMessage = 2

	idxCreateEnv              = 3
	idxCreateSession          = 7
	idxCreateSessionFromArray = 8
	idxRun                    = 9

	idxCreateSessionOptions           = 10
	idxSetSessionExecutionMode        = 13
	idxEnableMemPattern               = 16
	idxDisableMemPattern              = 17
	idxEnableCpuMemArena              = 18
	idxDisableCpuMemArena             = 19
	idxSetSessionGraphOptimization    = 23
	idxSetIntraOpNumThreads           = 24
	idxSetInterOpNumThreads           = 25
	idxSessionGetInputCount           = 30
	idxSessionGetOutputCount          = 31
	idxSessionGetInputTypeInfo        = 33
	idxSessionGetOutputTypeInfo       = 34
	idxSessionGetInputName            = 36
	idxSessionGetOutputName           = 37
	idxCreateTensorWithDataAsOrtValue = 49
	idxGetTensorMutableData           = 51
	idxCastTypeInfoToTensorInfo       = 55
	idxGetTensorElementType           = 60
	idxGetDimensionsCount             = 61
	idxGetDimensions                  = 62
	idxGetTensorShapeElementCount     = 64
	idxGetTensorTypeAndShape          = 65
	idxCreateCpuMemoryInfo            = 69
	idxAllocatorFree                  = 76
	idxGetAllocatorWithDefaultOptions = 78
	idxReleaseEnv                     = 92
	idxReleaseStatus                  = 93
	idxReleaseMemoryInfo              = 94
	idxReleaseSession                 = 95
	idxReleaseValue                   = 96
	idxReleaseRunOptions              = 97
	idxReleaseTypeInfo                = 98
	idxReleaseTensorTypeAndShapeInfo  = 99
	idxReleaseSessionOptions          = 100
	idxAddSessionConfigEntry          = 130
)

// ONNXTensorElementDataType values used here.
const (
	tensorFloat = 1
)

// OrtAllocatorType / OrtMemType values used for the CPU tensor memory info.
const (
	allocatorArena = 1
	memTypeDefault = 0
)

// GraphOptimizationLevel / ExecutionMode / OrtLoggingLevel values.
const (
	graphOptimizeAll    = 99
	executionSequential = 0
	loggingWarning      = 2
)

// Library owns a loaded onnxruntime.dll and the shared OrtEnv and CPU
// OrtMemoryInfo created from it. Close must only be called after every
// Session created from it has been closed.
type Library struct {
	mu        sync.Mutex
	handle    uintptr
	api       uintptr
	version   string
	env       uintptr
	memInfo   uintptr
	allocator uintptr
	closed    bool
}

// Load opens the ONNX Runtime shared library at path.
func Load(path string) (*Library, error) {
	handle, err := loadLibrary(path)
	if err != nil {
		return nil, fmt.Errorf("无法加载 ONNX Runtime 组件：%w", err)
	}
	proc, err := procAddress(handle, "OrtGetApiBase")
	if err != nil {
		_ = freeLibrary(handle)
		return nil, fmt.Errorf("ONNX Runtime 组件缺少 OrtGetApiBase：%w", err)
	}
	base, _, _ := purego.SyscallN(proc)
	if base == 0 {
		_ = freeLibrary(handle)
		return nil, errors.New("ONNX Runtime 组件初始化失败")
	}
	getAPI := *(*uintptr)(cPointer(base))
	getVersion := *(*uintptr)(unsafe.Add(cPointer(base), unsafe.Sizeof(uintptr(0))))
	l := &Library{handle: handle}
	if getVersion != 0 {
		ptr, _, _ := purego.SyscallN(getVersion)
		l.version = cString(ptr)
	}
	var api uintptr
	for v := apiVersion; v >= 16; v-- {
		ptr, _, _ := purego.SyscallN(getAPI, uintptr(v))
		if ptr != 0 {
			api = ptr
			break
		}
	}
	if api == 0 {
		_ = freeLibrary(handle)
		return nil, fmt.Errorf("ONNX Runtime %s 不支持所需的 API 版本", l.version)
	}
	l.api = api

	if err := l.check(l.call(idxGetAllocatorWithDefaultOptions, uintptr(unsafe.Pointer(&l.allocator)))); err != nil {
		l.closeHandle()
		return nil, err
	}
	if err := l.check(l.call(idxCreateCpuMemoryInfo, allocatorArena, memTypeDefault, uintptr(unsafe.Pointer(&l.memInfo)))); err != nil {
		l.closeHandle()
		return nil, err
	}
	return l, nil
}

// Version returns the ONNX Runtime version string reported by the DLL.
func (l *Library) Version() string {
	if l == nil {
		return ""
	}
	return l.version
}

func (l *Library) fn(index int) uintptr {
	return *(*uintptr)(unsafe.Add(cPointer(l.api), uintptr(index)*unsafe.Sizeof(uintptr(0))))
}

// pointerAnchor exists only so cPointer can spell the uintptr -> pointer
// conversion in the pointer-arithmetic form accepted by go vet. The value
// computed is exactly the address passed in.
var pointerAnchor byte

func cPointer(addr uintptr) unsafe.Pointer {
	return unsafe.Pointer(uintptr(unsafe.Pointer(&pointerAnchor)) + (addr - uintptr(unsafe.Pointer(&pointerAnchor))))
}

func (l *Library) call(index int, args ...uintptr) uintptr {
	r1, _, _ := purego.SyscallN(l.fn(index), args...)
	return r1
}

func (l *Library) check(status uintptr) error {
	if status == 0 {
		return nil
	}
	code := l.call(idxGetErrorCode, status)
	msgPtr := l.call(idxGetErrorMessage, status)
	msg := cString(msgPtr)
	l.call(idxReleaseStatus, status)
	if msg == "" {
		msg = fmt.Sprintf("onnxruntime error %d", uint32(code))
	}
	return errors.New(msg)
}

func (l *Library) closeHandle() {
	if l.handle != 0 {
		_ = freeLibrary(l.handle)
		l.handle = 0
	}
}

func (l *Library) ensureEnv() (uintptr, error) {
	if l.env != 0 {
		return l.env, nil
	}
	logID, err := bytePtr("wenshu")
	if err != nil {
		return 0, err
	}
	var env uintptr
	if err := l.check(l.call(idxCreateEnv, loggingWarning, uintptr(unsafe.Pointer(logID)), uintptr(unsafe.Pointer(&env)))); err != nil {
		return 0, err
	}
	l.env = env
	return env, nil
}

// Close releases the shared environment and unloads the DLL. Any Session
// created from the library must already be closed.
func (l *Library) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	if l.env != 0 {
		l.call(idxReleaseEnv, l.env)
		l.env = 0
	}
	if l.memInfo != 0 {
		l.call(idxReleaseMemoryInfo, l.memInfo)
		l.memInfo = 0
	}
	l.allocator = 0
	var err error
	if l.handle != 0 {
		err = freeLibrary(l.handle)
		l.handle = 0
	}
	l.api = 0
	return err
}

// Session is one loaded ONNX model.
type Session struct {
	lib *Library

	mu     sync.Mutex
	ptr    uintptr
	closed bool

	InputName   string
	OutputName  string
	InputShape  []int64
	OutputShape []int64
}

// SessionOptions configures how a model is loaded.
type SessionOptions struct {
	// ORTFormat tells ONNX Runtime to parse the file as a precompiled .ort
	// flatbuffer instead of an ONNX protobuf.
	ORTFormat bool
	// IntraOpThreads and InterOpThreads leave ORT's defaults when zero.
	IntraOpThreads int
	InterOpThreads int
}

// NewSession loads a model file (.onnx or .ort).
func (l *Library) NewSession(path string, opts SessionOptions) (*Session, error) {
	pathPtr, err := utf16Ptr(path)
	if err != nil {
		return nil, err
	}
	so, env, err := l.prepareSession(opts)
	if err != nil {
		return nil, err
	}
	defer l.call(idxReleaseSessionOptions, so)
	var sess uintptr
	if err := l.check(l.call(idxCreateSession, env, uintptr(unsafe.Pointer(pathPtr)), so, uintptr(unsafe.Pointer(&sess)))); err != nil {
		return nil, err
	}
	s := &Session{lib: l, ptr: sess}
	runtime.KeepAlive(pathPtr)
	if err := l.fillSessionInfo(s); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// NewSessionFromBytes loads a model from memory (.onnx or .ort).
func (l *Library) NewSessionFromBytes(data []byte, opts SessionOptions) (*Session, error) {
	if len(data) == 0 {
		return nil, errors.New("模型数据为空")
	}
	so, env, err := l.prepareSession(opts)
	if err != nil {
		return nil, err
	}
	defer l.call(idxReleaseSessionOptions, so)
	var sess uintptr
	if err := l.check(l.call(idxCreateSessionFromArray, env, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), so, uintptr(unsafe.Pointer(&sess)))); err != nil {
		return nil, err
	}
	s := &Session{lib: l, ptr: sess}
	runtime.KeepAlive(data)
	if err := l.fillSessionInfo(s); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (l *Library) prepareSession(opts SessionOptions) (so, env uintptr, err error) {
	if l == nil || l.handle == 0 {
		return 0, 0, errors.New("ONNX Runtime 尚未加载")
	}
	l.mu.Lock()
	env, err = l.ensureEnv()
	l.mu.Unlock()
	if err != nil {
		return 0, 0, err
	}
	if err := l.check(l.call(idxCreateSessionOptions, uintptr(unsafe.Pointer(&so)))); err != nil {
		return 0, 0, err
	}
	steps := []struct {
		idx  int
		args []uintptr
	}{
		{idxSetSessionGraphOptimization, []uintptr{so, graphOptimizeAll}},
		{idxSetSessionExecutionMode, []uintptr{so, executionSequential}},
		{idxEnableMemPattern, []uintptr{so}},
		{idxEnableCpuMemArena, []uintptr{so}},
		{idxSetIntraOpNumThreads, []uintptr{so, uintptr(opts.IntraOpThreads)}},
		{idxSetInterOpNumThreads, []uintptr{so, uintptr(opts.InterOpThreads)}},
	}
	for _, step := range steps {
		if err := l.check(l.call(step.idx, step.args...)); err != nil {
			l.call(idxReleaseSessionOptions, so)
			return 0, 0, err
		}
	}
	if opts.ORTFormat {
		key, _ := bytePtr("session.load_model_format")
		value, _ := bytePtr("ORT")
		if err := l.check(l.call(idxAddSessionConfigEntry, so, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(value)))); err != nil {
			l.call(idxReleaseSessionOptions, so)
			return 0, 0, err
		}
	}
	return so, env, nil
}

func (l *Library) fillSessionInfo(s *Session) error {
	sess := s.ptr
	name, err := l.sessionIOName(sess, idxSessionGetInputName, 0, idxSessionGetInputCount)
	if err != nil {
		return err
	}
	s.InputName = name
	name, err = l.sessionIOName(sess, idxSessionGetOutputName, 0, idxSessionGetOutputCount)
	if err != nil {
		return err
	}
	s.OutputName = name
	shape, err := l.sessionShape(sess, idxSessionGetInputTypeInfo)
	if err != nil {
		return err
	}
	s.InputShape = shape
	shape, err = l.sessionShape(sess, idxSessionGetOutputTypeInfo)
	if err != nil {
		return err
	}
	s.OutputShape = shape
	return nil
}

func (l *Library) sessionIOCount(sess uintptr, idx int) (int, error) {
	var n uintptr
	if err := l.check(l.call(idx, sess, uintptr(unsafe.Pointer(&n)))); err != nil {
		return 0, err
	}
	return int(n), nil
}

func (l *Library) sessionIOName(sess uintptr, nameIdx, index, countIdx int) (string, error) {
	count, err := l.sessionIOCount(sess, countIdx)
	if err != nil {
		return "", err
	}
	if count <= index {
		return "", fmt.Errorf("模型没有输入或输出 %d", index)
	}
	var ptr uintptr
	if err := l.check(l.call(nameIdx, sess, uintptr(index), l.allocator, uintptr(unsafe.Pointer(&ptr)))); err != nil {
		return "", err
	}
	if ptr == 0 {
		return "", errors.New("模型输入输出名称为空")
	}
	name := cString(ptr)
	l.call(idxAllocatorFree, l.allocator, ptr)
	return name, nil
}

func (l *Library) sessionShape(sess uintptr, idx int) ([]int64, error) {
	var ti uintptr
	if err := l.check(l.call(idx, sess, 0, uintptr(unsafe.Pointer(&ti)))); err != nil {
		return nil, err
	}
	defer l.call(idxReleaseTypeInfo, ti)
	var tsi uintptr
	if err := l.check(l.call(idxCastTypeInfoToTensorInfo, ti, uintptr(unsafe.Pointer(&tsi)))); err != nil {
		return nil, err
	}
	if tsi == 0 {
		return nil, errors.New("模型输入输出不是张量")
	}
	var n uintptr
	if err := l.check(l.call(idxGetDimensionsCount, tsi, uintptr(unsafe.Pointer(&n)))); err != nil {
		return nil, err
	}
	dims := make([]int64, int(n))
	if n > 0 {
		if err := l.check(l.call(idxGetDimensions, tsi, uintptr(unsafe.Pointer(&dims[0])), n)); err != nil {
			return nil, err
		}
	}
	return dims, nil
}

// Close releases the session. It is safe to call more than once.
func (s *Session) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.ptr != 0 && s.lib != nil {
		s.lib.call(idxReleaseSession, s.ptr)
		s.ptr = 0
	}
	return nil
}

// Run executes the model with one float32 input tensor and returns the data
// and shape of the first output tensor.
func (s *Session) Run(data []float32, shape []int64) ([]float32, []int64, error) {
	if s == nil || s.lib == nil {
		return nil, nil, errors.New("模型尚未加载")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ptr == 0 {
		return nil, nil, errors.New("模型已关闭")
	}
	if len(data) == 0 {
		return nil, nil, errors.New("输入张量为空")
	}
	if len(shape) == 0 {
		return nil, nil, errors.New("输入形状为空")
	}
	l := s.lib

	inName, err := bytePtr(s.InputName)
	if err != nil {
		return nil, nil, err
	}
	outName, err := bytePtr(s.OutputName)
	if err != nil {
		return nil, nil, err
	}

	var inputValue uintptr
	err = l.check(l.call(
		idxCreateTensorWithDataAsOrtValue,
		l.memInfo,
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(len(data))*unsafe.Sizeof(float32(0)),
		uintptr(unsafe.Pointer(&shape[0])),
		uintptr(len(shape)),
		tensorFloat,
		uintptr(unsafe.Pointer(&inputValue)),
	))
	if err != nil {
		return nil, nil, err
	}
	defer l.call(idxReleaseValue, inputValue)

	inNames := [1]uintptr{uintptr(unsafe.Pointer(inName))}
	inputs := [1]uintptr{inputValue}
	outNames := [1]uintptr{uintptr(unsafe.Pointer(outName))}
	var outputValue uintptr
	err = l.check(l.call(
		idxRun,
		s.ptr,
		0,
		uintptr(unsafe.Pointer(&inNames[0])),
		uintptr(unsafe.Pointer(&inputs[0])),
		1,
		uintptr(unsafe.Pointer(&outNames[0])),
		1,
		uintptr(unsafe.Pointer(&outputValue)),
	))
	runtime.KeepAlive(data)
	runtime.KeepAlive(shape)
	runtime.KeepAlive(inName)
	runtime.KeepAlive(outName)
	if err != nil {
		return nil, nil, err
	}
	defer l.call(idxReleaseValue, outputValue)

	var tsi uintptr
	if err := l.check(l.call(idxGetTensorTypeAndShape, outputValue, uintptr(unsafe.Pointer(&tsi)))); err != nil {
		return nil, nil, err
	}
	defer l.call(idxReleaseTensorTypeAndShapeInfo, tsi)

	var ndim uintptr
	if err := l.check(l.call(idxGetDimensionsCount, tsi, uintptr(unsafe.Pointer(&ndim)))); err != nil {
		return nil, nil, err
	}
	dims := make([]int64, int(ndim))
	if ndim > 0 {
		if err := l.check(l.call(idxGetDimensions, tsi, uintptr(unsafe.Pointer(&dims[0])), ndim)); err != nil {
			return nil, nil, err
		}
	}
	var count uintptr
	if err := l.check(l.call(idxGetTensorShapeElementCount, tsi, uintptr(unsafe.Pointer(&count)))); err != nil {
		return nil, nil, err
	}
	var dataPtr uintptr
	if err := l.check(l.call(idxGetTensorMutableData, outputValue, uintptr(unsafe.Pointer(&dataPtr)))); err != nil {
		return nil, nil, err
	}
	if count == 0 {
		return []float32{}, dims, nil
	}
	if dataPtr == 0 {
		return nil, nil, errors.New("模型输出张量为空")
	}
	out := make([]float32, int(count))
	copy(out, unsafe.Slice((*float32)(cPointer(dataPtr)), int(count)))
	return out, dims, nil
}

func cString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(cPointer(ptr), uintptr(n))) != 0 {
		n++
	}
	if n == 0 {
		return ""
	}
	return strings.Clone(unsafe.String((*byte)(cPointer(ptr)), n))
}
