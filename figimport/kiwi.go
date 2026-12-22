package figimport

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"slices"
)

// KiwiKind identifies a Kiwi schema definition kind per the MIT evanw/kiwi wire spec.
type KiwiKind uint8

const (
	KiwiEnum    KiwiKind = 0
	KiwiStruct  KiwiKind = 1
	KiwiMessage KiwiKind = 2
)

// Built-in Kiwi primitive type IDs (negative varint values in binary schemas).
const (
	KiwiTypeBool   int32 = -1
	KiwiTypeByte   int32 = -2
	KiwiTypeInt    int32 = -3
	KiwiTypeUint   int32 = -4
	KiwiTypeFloat  int32 = -5
	KiwiTypeString int32 = -6
	KiwiTypeInt64  int32 = -7
	KiwiTypeUint64 int32 = -8
)

const maxKiwiArrayLen = 16 << 20

// KiwiField describes one field or enum variant in a Kiwi definition.
type KiwiField struct {
	Name    string
	TypeID  int32
	IsArray bool
	Value   uint32 // message field tag or enum value
}

// KiwiDef describes one ENUM, STRUCT, or MESSAGE definition in a Kiwi schema.
type KiwiDef struct {
	Name        string
	Kind        KiwiKind
	Fields      []KiwiField
	fieldsByID  map[uint32]KiwiField
	fieldsByKey map[string]KiwiField
	enumsByVal  map[uint32]string
	enumsByName map[string]uint32
}

// KiwiSchema is a compiled binary Kiwi schema decoded dynamically from a file.
type KiwiSchema struct {
	Defs       []KiwiDef
	defsByName map[string]int
}

func (s *KiwiSchema) index() {
	s.defsByName = make(map[string]int, len(s.Defs))
	for i := range s.Defs {
		d := &s.Defs[i]
		s.defsByName[d.Name] = i
		d.fieldsByID = make(map[uint32]KiwiField, len(d.Fields))
		d.fieldsByKey = make(map[string]KiwiField, len(d.Fields))
		d.enumsByVal = make(map[uint32]string, len(d.Fields))
		d.enumsByName = make(map[string]uint32, len(d.Fields))
		for _, f := range d.Fields {
			d.fieldsByID[f.Value] = f
			d.fieldsByKey[f.Name] = f
			if d.Kind == KiwiEnum {
				d.enumsByVal[f.Value] = f.Name
				d.enumsByName[f.Name] = f.Value
			}
		}
	}
}

// Def returns the named definition if present.
func (s *KiwiSchema) Def(name string) (*KiwiDef, bool) {
	if s == nil {
		return nil, false
	}
	idx, ok := s.defsByName[name]
	if !ok {
		return nil, false
	}
	return &s.Defs[idx], true
}

// KiwiValue wraps a dynamically decoded Kiwi value with safe typed accessors.
type KiwiValue struct {
	Raw any
}

// Map returns Raw as a map[string]any, or nil if it is not a message/struct object.
func (v *KiwiValue) Map() map[string]any {
	if v == nil {
		return nil
	}
	m, _ := v.Raw.(map[string]any)
	return m
}

// Has reports whether key is present in the object map.
func (v *KiwiValue) Has(key string) bool {
	m := v.Map()
	if m == nil {
		return false
	}
	_, ok := m[key]
	return ok
}

// Get returns the raw value at key, or nil if absent.
func (v *KiwiValue) Get(key string) any {
	m := v.Map()
	if m == nil {
		return nil
	}
	return m[key]
}

// Object returns a nested message/struct field wrapped as *KiwiValue, or nil.
func (v *KiwiValue) Object(key string) *KiwiValue {
	m, ok := v.Get(key).(map[string]any)
	if !ok {
		return nil
	}
	return &KiwiValue{Raw: m}
}

// Array returns a slice field as []*KiwiValue for objects/scalars.
func (v *KiwiValue) Array(key string) []*KiwiValue {
	raw := v.Get(key)
	if raw == nil {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]*KiwiValue, len(items))
	for i, item := range items {
		out[i] = &KiwiValue{Raw: item}
	}
	return out
}

// String returns key as a string (including decoded enum names).
func (v *KiwiValue) String(key string) string {
	s, _ := v.Get(key).(string)
	return s
}

// Bool returns key as a bool.
func (v *KiwiValue) Bool(key string) bool {
	b, _ := v.Get(key).(bool)
	return b
}

// Bytes returns key as []byte.
func (v *KiwiValue) Bytes(key string) []byte {
	b, _ := v.Get(key).([]byte)
	return b
}

// Float returns key converted to float64, with ok indicating presence and numeric type.
func (v *KiwiValue) Float(key string) (float64, bool) {
	return asFloat64(v.Get(key))
}

// Int returns key converted to int64, with ok indicating presence and numeric type.
func (v *KiwiValue) Int(key string) (int64, bool) {
	return asInt64(v.Get(key))
}

// Uint returns key converted to uint64, with ok indicating presence and numeric type.
func (v *KiwiValue) Uint(key string) (uint64, bool) {
	return asUint64(v.Get(key))
}

func asFloat64(raw any) (float64, bool) {
	switch n := raw.(type) {
	case float32:
		return float64(n), true
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	}
	return 0, false
}

func asInt64(raw any) (int64, bool) {
	switch n := raw.(type) {
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint:
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(n), true
	case float32:
		return int64(n), true
	case float64:
		return int64(n), true
	}
	return 0, false
}

func asUint64(raw any) (uint64, bool) {
	switch n := raw.(type) {
	case uint:
		return uint64(n), true
	case uint8:
		return uint64(n), true
	case uint32:
		return uint64(n), true
	case uint64:
		return n, true
	case int:
		if n >= 0 {
			return uint64(n), true
		}
	case int32:
		if n >= 0 {
			return uint64(n), true
		}
	case int64:
		if n >= 0 {
			return uint64(n), true
		}
	}
	return 0, false
}

// DecodeSchema parses a binary Kiwi schema definition.
func DecodeSchema(data []byte) (*KiwiSchema, error) {
	r := &kiwiReader{data: data}
	defCount, err := r.readVarUint()
	if err != nil {
		return nil, fmt.Errorf("kiwi schema definition count: %w", err)
	}
	if int(defCount) > len(data) {
		return nil, fmt.Errorf("kiwi schema definition count %d exceeds buffer", defCount)
	}
	defs := make([]KiwiDef, defCount)
	for i := range defs {
		name, err := r.readString()
		if err != nil {
			return nil, fmt.Errorf("kiwi schema def %d name: %w", i, err)
		}
		kindByte, err := r.readByte()
		if err != nil {
			return nil, fmt.Errorf("kiwi schema def %q kind: %w", name, err)
		}
		kind := KiwiKind(kindByte)
		if kind > KiwiMessage {
			return nil, fmt.Errorf("kiwi schema def %q has invalid kind %d", name, kindByte)
		}
		fieldCount, err := r.readVarUint()
		if err != nil {
			return nil, fmt.Errorf("kiwi schema def %q field count: %w", name, err)
		}
		if int(fieldCount) > r.remaining() {
			return nil, fmt.Errorf("kiwi schema def %q field count %d exceeds buffer", name, fieldCount)
		}
		fields := make([]KiwiField, fieldCount)
		for j := range fields {
			fname, err := r.readString()
			if err != nil {
				return nil, fmt.Errorf("kiwi schema def %q field %d name: %w", name, j, err)
			}
			typeID, err := r.readVarInt()
			if err != nil {
				return nil, fmt.Errorf("kiwi schema def %q field %q type: %w", name, fname, err)
			}
			isArrayByte, err := r.readByte()
			if err != nil {
				return nil, fmt.Errorf("kiwi schema def %q field %q array flag: %w", name, fname, err)
			}
			value, err := r.readVarUint()
			if err != nil {
				return nil, fmt.Errorf("kiwi schema def %q field %q value: %w", name, fname, err)
			}
			if kind == KiwiEnum {
				typeID = 0
			}
			fields[j] = KiwiField{
				Name:    fname,
				TypeID:  typeID,
				IsArray: (isArrayByte & 1) != 0,
				Value:   value,
			}
		}
		defs[i] = KiwiDef{Name: name, Kind: kind, Fields: fields}
	}
	schema := &KiwiSchema{Defs: defs}
	schema.index()
	for i := range schema.Defs {
		d := &schema.Defs[i]
		if d.Kind == KiwiEnum {
			continue
		}
		for _, f := range d.Fields {
			if f.TypeID < KiwiTypeUint64 || int(f.TypeID) >= len(schema.Defs) {
				return nil, fmt.Errorf("kiwi schema def %q field %q references invalid type %d", d.Name, f.Name, f.TypeID)
			}
		}
	}
	return schema, nil
}

// EncodeSchema serializes a KiwiSchema into its canonical binary representation.
func EncodeSchema(schema *KiwiSchema) ([]byte, error) {
	if schema == nil {
		return nil, errors.New("kiwi schema is nil")
	}
	var w kiwiWriter
	w.writeVarUint(uint32(len(schema.Defs)))
	for _, d := range schema.Defs {
		if d.Kind > KiwiMessage {
			return nil, fmt.Errorf("kiwi schema def %q has invalid kind %d", d.Name, d.Kind)
		}
		w.writeString(d.Name)
		w.writeByte(byte(d.Kind))
		w.writeVarUint(uint32(len(d.Fields)))
		for _, f := range d.Fields {
			w.writeString(f.Name)
			if d.Kind == KiwiEnum {
				w.writeVarInt(0)
				w.writeByte(0)
			} else {
				w.writeVarInt(f.TypeID)
				if f.IsArray {
					w.writeByte(1)
				} else {
					w.writeByte(0)
				}
			}
			w.writeVarUint(f.Value)
		}
	}
	return w.buf, nil
}

// DecodeMessage decodes a binary Kiwi message of typeName (defaults to "Message"
// or the first MESSAGE definition when empty) against schema.
func DecodeMessage(schema *KiwiSchema, typeName string, data []byte) (*KiwiValue, error) {
	if schema == nil {
		return nil, errors.New("kiwi schema is nil")
	}
	if schema.defsByName == nil {
		schema.index()
	}
	def, err := resolveRootDef(schema, typeName)
	if err != nil {
		return nil, err
	}
	r := &kiwiReader{data: data}
	val, err := decodeDef(schema, def, r)
	if err != nil {
		return nil, err
	}
	return &KiwiValue{Raw: val}, nil
}

// EncodeMessage encodes a map[string]any message against schema and typeName.
func EncodeMessage(schema *KiwiSchema, typeName string, msg map[string]any) ([]byte, error) {
	if schema == nil {
		return nil, errors.New("kiwi schema is nil")
	}
	if schema.defsByName == nil {
		schema.index()
	}
	def, err := resolveRootDef(schema, typeName)
	if err != nil {
		return nil, err
	}
	var w kiwiWriter
	if err := encodeDef(schema, def, msg, &w); err != nil {
		return nil, err
	}
	return w.buf, nil
}

func resolveRootDef(schema *KiwiSchema, typeName string) (*KiwiDef, error) {
	if typeName != "" {
		def, ok := schema.Def(typeName)
		if !ok {
			return nil, fmt.Errorf("kiwi type %q not found in schema", typeName)
		}
		return def, nil
	}
	if def, ok := schema.Def("Message"); ok {
		return def, nil
	}
	for i := range schema.Defs {
		if schema.Defs[i].Kind == KiwiMessage {
			return &schema.Defs[i], nil
		}
	}
	return nil, errors.New("kiwi schema contains no MESSAGE definition")
}

func decodeDef(schema *KiwiSchema, def *KiwiDef, r *kiwiReader) (any, error) {
	switch def.Kind {
	case KiwiEnum:
		v, err := r.readVarUint()
		if err != nil {
			return nil, err
		}
		if name, ok := def.enumsByVal[v]; ok {
			return name, nil
		}
		return fmt.Sprintf("UNKNOWN_%d", v), nil
	case KiwiStruct:
		obj := make(map[string]any, len(def.Fields))
		for _, f := range def.Fields {
			v, err := decodeFieldValue(schema, f, r)
			if err != nil {
				return nil, fmt.Errorf("struct %s.%s: %w", def.Name, f.Name, err)
			}
			obj[f.Name] = v
		}
		return obj, nil
	case KiwiMessage:
		obj := map[string]any{}
		for {
			id, err := r.readVarUint()
			if err != nil {
				return nil, fmt.Errorf("message %s field tag: %w", def.Name, err)
			}
			if id == 0 {
				return obj, nil
			}
			f, ok := def.fieldsByID[id]
			if !ok {
				return nil, fmt.Errorf("message %s has unknown field tag %d", def.Name, id)
			}
			v, err := decodeFieldValue(schema, f, r)
			if err != nil {
				return nil, fmt.Errorf("message %s.%s: %w", def.Name, f.Name, err)
			}
			obj[f.Name] = v
		}
	default:
		return nil, fmt.Errorf("unsupported kiwi kind %d", def.Kind)
	}
}

func decodeFieldValue(schema *KiwiSchema, f KiwiField, r *kiwiReader) (any, error) {
	if !f.IsArray {
		return decodeSingle(schema, f.TypeID, r)
	}
	length, err := r.readVarUint()
	if err != nil {
		return nil, err
	}
	if length > maxKiwiArrayLen {
		return nil, fmt.Errorf("array length %d exceeds limit", length)
	}
	if f.TypeID == KiwiTypeByte {
		return r.readBytes(int(length))
	}
	if int(length) > r.remaining() {
		return nil, fmt.Errorf("array length %d exceeds remaining %d bytes", length, r.remaining())
	}
	items := make([]any, length)
	for i := range items {
		v, err := decodeSingle(schema, f.TypeID, r)
		if err != nil {
			return nil, fmt.Errorf("[%d]: %w", i, err)
		}
		items[i] = v
	}
	return items, nil
}

func decodeSingle(schema *KiwiSchema, typeID int32, r *kiwiReader) (any, error) {
	switch typeID {
	case KiwiTypeBool:
		b, err := r.readByte()
		return b != 0, err
	case KiwiTypeByte:
		return r.readByte()
	case KiwiTypeInt:
		return r.readVarInt()
	case KiwiTypeUint:
		return r.readVarUint()
	case KiwiTypeFloat:
		return r.readVarFloat()
	case KiwiTypeString:
		return r.readString()
	case KiwiTypeInt64:
		return r.readVarInt64()
	case KiwiTypeUint64:
		return r.readVarUint64()
	default:
		if typeID < 0 || int(typeID) >= len(schema.Defs) {
			return nil, fmt.Errorf("invalid kiwi type ID %d", typeID)
		}
		return decodeDef(schema, &schema.Defs[typeID], r)
	}
}

func encodeDef(schema *KiwiSchema, def *KiwiDef, val any, w *kiwiWriter) error {
	switch def.Kind {
	case KiwiEnum:
		switch v := val.(type) {
		case string:
			id, ok := def.enumsByName[v]
			if !ok {
				return fmt.Errorf("enum %s has no value %q", def.Name, v)
			}
			w.writeVarUint(id)
			return nil
		default:
			u, ok := asUint64(val)
			if !ok {
				return fmt.Errorf("enum %s expects string or uint, got %T", def.Name, val)
			}
			w.writeVarUint(uint32(u))
			return nil
		}
	case KiwiStruct:
		obj, ok := val.(map[string]any)
		if !ok {
			return fmt.Errorf("struct %s expects map[string]any, got %T", def.Name, val)
		}
		for _, f := range def.Fields {
			fv, exists := obj[f.Name]
			if !exists {
				return fmt.Errorf("struct %s missing required field %q", def.Name, f.Name)
			}
			if err := encodeFieldValue(schema, f, fv, w); err != nil {
				return fmt.Errorf("struct %s.%s: %w", def.Name, f.Name, err)
			}
		}
		return nil
	case KiwiMessage:
		obj, ok := val.(map[string]any)
		if !ok {
			return fmt.Errorf("message %s expects map[string]any, got %T", def.Name, val)
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(a, b string) int {
			fa := def.fieldsByKey[a].Value
			fb := def.fieldsByKey[b].Value
			switch {
			case fa < fb:
				return -1
			case fa > fb:
				return 1
			default:
				return 0
			}
		})
		for _, k := range keys {
			f, exists := def.fieldsByKey[k]
			if !exists {
				return fmt.Errorf("message %s has no field %q", def.Name, k)
			}
			w.writeVarUint(f.Value)
			if err := encodeFieldValue(schema, f, obj[k], w); err != nil {
				return fmt.Errorf("message %s.%s: %w", def.Name, f.Name, err)
			}
		}
		w.writeVarUint(0)
		return nil
	default:
		return fmt.Errorf("unsupported kiwi kind %d", def.Kind)
	}
}

func encodeFieldValue(schema *KiwiSchema, f KiwiField, val any, w *kiwiWriter) error {
	if !f.IsArray {
		return encodeSingle(schema, f.TypeID, val, w)
	}
	if f.TypeID == KiwiTypeByte {
		b, ok := val.([]byte)
		if !ok {
			return fmt.Errorf("byte[] expects []byte, got %T", val)
		}
		w.writeVarUint(uint32(len(b)))
		w.buf = append(w.buf, b...)
		return nil
	}
	items, ok := val.([]any)
	if !ok {
		return fmt.Errorf("array expects []any, got %T", val)
	}
	w.writeVarUint(uint32(len(items)))
	for i, item := range items {
		if err := encodeSingle(schema, f.TypeID, item, w); err != nil {
			return fmt.Errorf("[%d]: %w", i, err)
		}
	}
	return nil
}

func encodeSingle(schema *KiwiSchema, typeID int32, val any, w *kiwiWriter) error {
	switch typeID {
	case KiwiTypeBool:
		b, ok := val.(bool)
		if !ok {
			return fmt.Errorf("bool expects bool, got %T", val)
		}
		if b {
			w.writeByte(1)
		} else {
			w.writeByte(0)
		}
		return nil
	case KiwiTypeByte:
		u, ok := asUint64(val)
		if !ok {
			return fmt.Errorf("byte expects numeric value, got %T", val)
		}
		w.writeByte(byte(u))
		return nil
	case KiwiTypeInt:
		n, ok := asInt64(val)
		if !ok {
			return fmt.Errorf("int expects numeric value, got %T", val)
		}
		w.writeVarInt(int32(n))
		return nil
	case KiwiTypeUint:
		u, ok := asUint64(val)
		if !ok {
			return fmt.Errorf("uint expects numeric value, got %T", val)
		}
		w.writeVarUint(uint32(u))
		return nil
	case KiwiTypeFloat:
		f, ok := asFloat64(val)
		if !ok {
			return fmt.Errorf("float expects numeric value, got %T", val)
		}
		w.writeVarFloat(float32(f))
		return nil
	case KiwiTypeString:
		s, ok := val.(string)
		if !ok {
			return fmt.Errorf("string expects string, got %T", val)
		}
		w.writeString(s)
		return nil
	case KiwiTypeInt64:
		n, ok := asInt64(val)
		if !ok {
			return fmt.Errorf("int64 expects numeric value, got %T", val)
		}
		w.writeVarInt64(n)
		return nil
	case KiwiTypeUint64:
		u, ok := asUint64(val)
		if !ok {
			return fmt.Errorf("uint64 expects numeric value, got %T", val)
		}
		w.writeVarUint64(u)
		return nil
	default:
		if typeID < 0 || int(typeID) >= len(schema.Defs) {
			return fmt.Errorf("invalid kiwi type ID %d", typeID)
		}
		return encodeDef(schema, &schema.Defs[typeID], val, w)
	}
}

type kiwiReader struct {
	data []byte
	pos  int
}

func (r *kiwiReader) remaining() int {
	return len(r.data) - r.pos
}

func (r *kiwiReader) readByte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, errors.New("unexpected EOF")
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *kiwiReader) readBytes(n int) ([]byte, error) {
	if n < 0 || n > r.remaining() {
		return nil, errors.New("unexpected EOF")
	}
	out := make([]byte, n)
	copy(out, r.data[r.pos:r.pos+n])
	r.pos += n
	return out, nil
}

func (r *kiwiReader) readVarUint() (uint32, error) {
	var shift uint
	var result uint32
	for {
		b, err := r.readByte()
		if err != nil {
			return 0, err
		}
		result |= uint32(b&0x7f) << shift
		shift += 7
		if (b&0x80) == 0 || shift >= 35 {
			return result, nil
		}
	}
}

func (r *kiwiReader) readVarInt() (int32, error) {
	u, err := r.readVarUint()
	if err != nil {
		return 0, err
	}
	if u&1 != 0 {
		return int32(^(u >> 1)), nil
	}
	return int32(u >> 1), nil
}

// readVarUint64 follows evanw/kiwi's 9-byte format: bytes 0..7 carry 7 data bits
// plus continuation bit, and byte 8 carries all 8 remaining bits.
func (r *kiwiReader) readVarUint64() (uint64, error) {
	var shift uint
	var result uint64
	for {
		b, err := r.readByte()
		if err != nil {
			return 0, err
		}
		if shift == 56 {
			result |= uint64(b) << shift
			return result, nil
		}
		result |= uint64(b&0x7f) << shift
		if (b & 0x80) == 0 {
			return result, nil
		}
		shift += 7
	}
}

func (r *kiwiReader) readVarInt64() (int64, error) {
	u, err := r.readVarUint64()
	if err != nil {
		return 0, err
	}
	if u&1 != 0 {
		return int64(^(u >> 1)), nil
	}
	return int64(u >> 1), nil
}

// readVarFloat decodes Kiwi's rotated 32-bit float where the exponent occupies
// the lowest byte so zero and denormals compress to a single 0x00 byte.
func (r *kiwiReader) readVarFloat() (float32, error) {
	first, err := r.readByte()
	if err != nil {
		return 0, err
	}
	if first == 0 {
		return 0, nil
	}
	if r.remaining() < 3 {
		return 0, errors.New("unexpected EOF reading float")
	}
	bits := uint32(first) |
		uint32(r.data[r.pos])<<8 |
		uint32(r.data[r.pos+1])<<16 |
		uint32(r.data[r.pos+2])<<24
	r.pos += 3
	bits = (bits << 23) | (bits >> 9)
	return math.Float32frombits(bits), nil
}

func (r *kiwiReader) readString() (string, error) {
	idx := bytes.IndexByte(r.data[r.pos:], 0)
	if idx < 0 {
		return "", errors.New("unterminated string")
	}
	s := string(r.data[r.pos : r.pos+idx])
	r.pos += idx + 1
	return s, nil
}

type kiwiWriter struct {
	buf []byte
}

func (w *kiwiWriter) writeByte(b byte) {
	w.buf = append(w.buf, b)
}

func (w *kiwiWriter) writeVarUint(v uint32) {
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			w.buf = append(w.buf, b|0x80)
		} else {
			w.buf = append(w.buf, b)
			return
		}
	}
}

func (w *kiwiWriter) writeVarInt(v int32) {
	u := uint32(v) << 1
	if v < 0 {
		u = ^u
	}
	w.writeVarUint(u)
}

func (w *kiwiWriter) writeVarUint64(v uint64) {
	var shift uint
	for {
		if shift == 56 {
			w.buf = append(w.buf, byte(v))
			return
		}
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			w.buf = append(w.buf, b|0x80)
			shift += 7
		} else {
			w.buf = append(w.buf, b)
			return
		}
	}
}

func (w *kiwiWriter) writeVarInt64(v int64) {
	u := uint64(v) << 1
	if v < 0 {
		u = ^u
	}
	w.writeVarUint64(u)
}

func (w *kiwiWriter) writeVarFloat(v float32) {
	bits := math.Float32bits(v)
	bits = (bits >> 23) | (bits << 9)
	if (bits & 0xff) == 0 {
		w.buf = append(w.buf, 0)
		return
	}
	w.buf = append(w.buf, byte(bits), byte(bits>>8), byte(bits>>16), byte(bits>>24))
}

func (w *kiwiWriter) writeString(s string) {
	w.buf = append(w.buf, s...)
	w.buf = append(w.buf, 0)
}
