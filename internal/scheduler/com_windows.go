// Package scheduler manages only the current user's Backrun tasks.
package scheduler

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"

	"github.com/amorphobia/backrun/internal/i18n"
	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

const folderPath = "\\Backrun"

type comError struct {
	op   string
	code uint32
}

func (e *comError) Error() string {
	return fmt.Sprintf(i18n.Text().AppCOMFailure, e.op, e.code, syscall.Errno(e.code))
}
func (e *comError) HRESULT() uint32 { return e.code }

func failure(op string, err error) error {
	var oe *ole.OleError
	if !errors.As(err, &oe) {
		return fmt.Errorf("%s: %w", op, err)
	}
	code := uint32(oe.Code())
	if ex, ok := oe.SubError().(ole.EXCEPINFO); ok && ex.SCODE() != 0 {
		code = ex.SCODE()
	}
	return &comError{op, code}
}

func missing(err error) bool {
	var ce *comError
	return errors.As(err, &ce) && (ce.code == 0x80070002 || ce.code == 0x80070003)
}

// A batch owns the returned VARIANTs, including all nested IDispatch references.
// The first failure stops subsequent calls (in particular, registration).
type batch struct {
	err     error
	results []*ole.VARIANT
}

func (b *batch) close() {
	for i := len(b.results) - 1; i >= 0; i-- {
		_ = b.results[i].Clear()
	}
}

func (b *batch) invoke(obj *ole.IDispatch, kind int16, name string, args ...any) any {
	if b.err != nil {
		return nil
	}
	v, err := obj.InvokeWithOptionalArgs(name, kind, args)
	if v != nil {
		b.results = append(b.results, v)
	}
	if err != nil {
		b.err = failure(name, err)
		return nil
	}
	if v == nil {
		return nil
	}
	return v.Value()
}

func (b *batch) dispatch(obj *ole.IDispatch, kind int16, name string, args ...any) *ole.IDispatch {
	d, _ := b.invoke(obj, kind, name, args...).(*ole.IDispatch)
	if d == nil && b.err == nil {
		b.err = fmt.Errorf(i18n.Text().AppCOMObject, name)
	}
	return d
}
func (b *batch) method(obj *ole.IDispatch, name string, args ...any) *ole.IDispatch {
	return b.dispatch(obj, ole.DISPATCH_METHOD, name, args...)
}
func (b *batch) object(obj *ole.IDispatch, name string, args ...any) *ole.IDispatch {
	return b.dispatch(obj, ole.DISPATCH_PROPERTYGET, name, args...)
}
func (b *batch) call(obj *ole.IDispatch, name string, args ...any) {
	b.invoke(obj, ole.DISPATCH_METHOD, name, args...)
}
func (b *batch) put(obj *ole.IDispatch, name string, value any) {
	b.invoke(obj, ole.DISPATCH_PROPERTYPUT, name, value)
}
func (b *batch) get(obj *ole.IDispatch, name string) any {
	return b.invoke(obj, ole.DISPATCH_PROPERTYGET, name)
}
func (b *batch) number(obj *ole.IDispatch, name string) int32 {
	n, ok := b.get(obj, name).(int32)
	if b.err == nil && !ok {
		b.err = fmt.Errorf(i18n.Text().AppCOMInteger, name)
	}
	return n
}
func (b *batch) text(obj *ole.IDispatch, name string) string {
	s, ok := b.get(obj, name).(string)
	if b.err == nil && !ok {
		b.err = fmt.Errorf(i18n.Text().AppCOMText, name)
	}
	return s
}

type Store struct {
	sid             string
	service, folder *ole.IDispatch
	refs            batch
}

// Open and Close must be paired on the same goroutine. Reads never create folders.
func Open(create bool) (*Store, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf(i18n.Text().AppReadSID, err)
	}
	s := &Store{sid: user.User.Sid.String()}
	runtime.LockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		var oe *ole.OleError
		if !errors.As(err, &oe) || oe.Code() != 1 { // S_FALSE also requires CoUninitialize.
			runtime.UnlockOSThread()
			return nil, failure("CoInitializeEx", err)
		}
	}
	if err := s.connect(create); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() {
	s.refs.close()
	if s.service != nil {
		s.service.Release()
	}
	ole.CoUninitialize()
	runtime.UnlockOSThread()
}

func (s *Store) connect(create bool) error {
	unknown, err := oleutil.CreateObject("Schedule.Service")
	if err != nil {
		return failure("Schedule.Service", err)
	}
	defer unknown.Release()
	s.service, err = unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return failure("Schedule.Service.QueryInterface", err)
	}
	b := &s.refs
	b.call(s.service, "Connect")
	if b.err != nil {
		return b.err
	}
	s.folder = b.method(s.service, "GetFolder", folderPath)
	if missing(b.err) {
		b.err = nil
		if create {
			root := b.method(s.service, "GetFolder", "\\")
			s.folder = b.method(root, "CreateFolder", "Backrun", nil)
			if b.err != nil {
				var ce *comError
				if errors.As(b.err, &ce) && ce.code == 0x800700b7 {
					b.err = nil
					s.folder = b.method(s.service, "GetFolder", folderPath)
				}
			}
		}
	}
	if b.err != nil {
		return fmt.Errorf("%s: %w", folderPath, b.err)
	}
	return nil
}
