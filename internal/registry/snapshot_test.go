package registry

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/acmpca"
	"github.com/sivchari/kumo/internal/service/athena"
)

// TestSnapshots_LoadWhatTheySave saves, for every service, a state with all its
// exported fields set and loads it again, as a restart does.
func TestSnapshots_LoadWhatTheySave(t *testing.T) {
	t.Parallel()

	values := validValues(t)

	forEachStorage(t, func(t *testing.T, name string, storageType reflect.Type) {
		t.Helper()

		checkSnapshot(t, name, storageType, values)
	})
}

// forEachStorage runs check on the storage of every service that has a
// snapshot, each in a parallel subtest.
func forEachStorage(t *testing.T, check func(t *testing.T, name string, storageType reflect.Type)) {
	t.Helper()

	// These services keep nothing in a snapshot of their own: SES v1 keeps its
	// state in the store of SES v2.
	stateless := map[string]bool{"cloudcontrol": true, "comprehend": true, "dynamodbstreams": true, "ses": true}

	for _, svc := range service.Services() {
		t.Run(svc.Name(), func(t *testing.T) {
			t.Parallel()

			storageType := storageTypeOf(svc)
			if storageType == nil || !storageType.Implements(reflect.TypeFor[json.Marshaler]()) {
				if !stateless[svc.Name()] {
					t.Fatalf("no storage field with a snapshot found in %T", svc)
				}

				return
			}

			check(t, svc.Name(), storageType)
		})
	}
}

// newStorage returns an empty storage of the service.
func newStorage(name string, storageType reflect.Type) any {
	switch name {
	case "acmpca":
		// It only works as its constructor leaves it.
		return acmpca.NewMemoryStorage()
	case "athena":
		// Loading adds the workgroup that the constructor already made.
		return athena.NewMemoryStorage()
	}

	return reflect.New(storageType.Elem()).Interface()
}

func unmarshaler(t *testing.T, storage any) json.Unmarshaler {
	t.Helper()

	u, ok := storage.(json.Unmarshaler)
	if !ok {
		t.Fatalf("%T saves a snapshot that it cannot load", storage)
	}

	return u
}

func checkSnapshot(t *testing.T, name string, storageType reflect.Type, values map[reflect.Type]any) {
	t.Helper()

	// Loading these rewrites what older versions saved, which the values set
	// here look like.
	migrates := map[string]bool{"dynamodb": true, "ec2": true, "iam": true, "route53": true}

	saved := newStorage(name, storageType)
	fill(reflect.ValueOf(saved).Elem(), values, 0)
	data := marshal(t, saved)

	loaded := newStorage(name, storageType)

	if err := unmarshaler(t, loaded).UnmarshalJSON(data); err != nil {
		t.Fatalf("the saved state does not load: %v", err)
	}

	if again := marshal(t, loaded); !migrates[name] && !bytes.Equal(data, again) {
		at := 0
		for at < min(len(data), len(again)) && data[at] == again[at] {
			at++
		}

		from := max(at-200, 0)
		t.Errorf("loading changed the state at byte %d\nsaved:  %s\nloaded: %s",
			at, data[from:min(at+200, len(data))], again[from:min(at+200, len(again))])
	}
}

// storageTypeOf returns the type behind the storage field of svc, or nil.
func storageTypeOf(svc service.Service) reflect.Type {
	field := reflect.ValueOf(svc).Elem().FieldByName("storage")

	switch {
	case !field.IsValid():
		return nil
	case field.Kind() == reflect.Interface:
		return field.Elem().Type()
	default:
		return field.Type()
	}
}

func marshal(t *testing.T, storage any) []byte {
	t.Helper()

	marshaler, ok := storage.(json.Marshaler)
	if !ok {
		t.Fatalf("%T cannot be saved", storage)
	}

	data, err := marshaler.MarshalJSON()
	if err != nil {
		t.Fatalf("save: %v", err)
	}

	return data
}

// validValues returns values for the types that setting one field after another
// would not make valid.
func validValues(t *testing.T) map[reflect.Type]any {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	return map[reflect.Type]any{
		reflect.TypeFor[time.Time]():       time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		reflect.TypeFor[json.RawMessage](): json.RawMessage(`{"k":"v"}`),
		reflect.TypeFor[*rsa.PrivateKey](): key,
	}
}

// fill sets v, and what it holds, to values that are not zero, so that each
// type in a state is written and read. The depth ends recursive types.
// Functions and channels are never part of a state.
func fill(v reflect.Value, values map[reflect.Type]any, depth int) {
	if !v.CanSet() || depth > 12 {
		return
	}

	value, ok := values[v.Type()]

	switch {
	case ok:
		v.Set(reflect.ValueOf(value))
	case v.CanInt():
		v.SetInt(1)
	case v.CanUint():
		v.SetUint(1)
	case v.CanFloat():
		v.SetFloat(1.5)
	case v.Kind() == reflect.Bool:
		v.SetBool(true)
	case v.Kind() == reflect.String:
		v.SetString("x")
	case v.Kind() == reflect.Interface && v.NumMethod() == 0:
		v.Set(reflect.ValueOf("x"))
	default:
		fillHeld(v, values, depth+1)
	}
}

// fillHeld fills what a composite value holds.
func fillHeld(v reflect.Value, values map[reflect.Type]any, depth int) {
	switch {
	case v.Kind() == reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), values, depth)
	case v.Kind() == reflect.Struct:
		for i := range v.NumField() {
			fill(v.Field(i), values, depth)
		}
	case v.Kind() == reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0), values, depth)
	case v.Kind() == reflect.Array:
		for i := range v.Len() {
			fill(v.Index(i), values, depth)
		}
	case v.Kind() == reflect.Map:
		key, elem := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(key, values, depth)
		fill(elem, values, depth)

		if v.IsNil() {
			v.Set(reflect.MakeMap(v.Type()))
		}

		v.SetMapIndex(key, elem)
	}
}
