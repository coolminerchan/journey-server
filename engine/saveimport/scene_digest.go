package saveimport

import (
	"encoding/binary"
	"errors"
	"math"
	"sort"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// The collector uses Python upb deterministic serialization for its descriptive
// scene digest. Numeric map entries there are descending; Go's deterministic
// marshaler orders them ascending. Reproduce the producer's encoding for this
// typed index only; game packets continue to use the ordinary protobuf codec.
func collectorSceneBytes(message protoreflect.Message, depth int) ([]byte, error) {
	if depth > 100 {
		return nil, errors.New("场景数据嵌套过深")
	}
	fields := []protoreflect.FieldDescriptor{}
	message.Range(func(f protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		fields = append(fields, f)
		return true
	})
	sort.Slice(fields, func(i, j int) bool { return fields[i].Number() < fields[j].Number() })
	var out []byte
	for _, f := range fields {
		value := message.Get(f)
		if f.IsMap() {
			m := value.Map()
			keys := []protoreflect.MapKey{}
			m.Range(func(k protoreflect.MapKey, _ protoreflect.Value) bool { keys = append(keys, k); return true })
			sort.Slice(keys, func(i, j int) bool {
				switch f.MapKey().Kind() {
				case protoreflect.StringKind:
					return keys[i].String() < keys[j].String()
				case protoreflect.BoolKind:
					return keys[i].Bool() && !keys[j].Bool()
				case protoreflect.Uint32Kind, protoreflect.Uint64Kind, protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
					return keys[i].Uint() > keys[j].Uint()
				default:
					return keys[i].Int() > keys[j].Int()
				}
			})
			for _, key := range keys {
				entry, err := collectorField(nil, 1, f.MapKey(), key.Value(), depth+1)
				if err != nil {
					return nil, err
				}
				entry, err = collectorField(entry, 2, f.MapValue(), m.Get(key), depth+1)
				if err != nil {
					return nil, err
				}
				out = protowire.AppendTag(out, f.Number(), protowire.BytesType)
				out = protowire.AppendBytes(out, entry)
			}
			continue
		}
		if f.IsList() {
			list := value.List()
			if f.IsPacked() {
				var body []byte
				for i := 0; i < list.Len(); i++ {
					raw, _, err := collectorAtom(f.Kind(), list.Get(i), depth)
					if err != nil {
						return nil, err
					}
					body = append(body, raw...)
				}
				out = protowire.AppendTag(out, f.Number(), protowire.BytesType)
				out = protowire.AppendBytes(out, body)
			} else {
				for i := 0; i < list.Len(); i++ {
					var err error
					out, err = collectorField(out, f.Number(), f, list.Get(i), depth)
					if err != nil {
						return nil, err
					}
				}
			}
			continue
		}
		var err error
		out, err = collectorField(out, f.Number(), f, value, depth)
		if err != nil {
			return nil, err
		}
	}
	return append(out, message.GetUnknown()...), nil
}
func collectorField(out []byte, number protoreflect.FieldNumber, f protoreflect.FieldDescriptor, value protoreflect.Value, depth int) ([]byte, error) {
	body, kind, err := collectorAtom(f.Kind(), value, depth)
	if err != nil {
		return nil, err
	}
	out = protowire.AppendTag(out, number, kind)
	if kind == protowire.BytesType {
		return protowire.AppendBytes(out, body), nil
	}
	return append(out, body...), nil
}
func collectorAtom(kind protoreflect.Kind, value protoreflect.Value, depth int) ([]byte, protowire.Type, error) {
	switch kind {
	case protoreflect.MessageKind:
		b, e := collectorSceneBytes(value.Message(), depth+1)
		return b, protowire.BytesType, e
	case protoreflect.StringKind:
		return []byte(value.String()), protowire.BytesType, nil
	case protoreflect.BytesKind:
		return value.Bytes(), protowire.BytesType, nil
	case protoreflect.BoolKind:
		n := uint64(0)
		if value.Bool() {
			n = 1
		}
		return protowire.AppendVarint(nil, n), protowire.VarintType, nil
	case protoreflect.EnumKind:
		return protowire.AppendVarint(nil, uint64(value.Enum())), protowire.VarintType, nil
	case protoreflect.Int32Kind, protoreflect.Int64Kind:
		return protowire.AppendVarint(nil, uint64(value.Int())), protowire.VarintType, nil
	case protoreflect.Uint32Kind, protoreflect.Uint64Kind:
		return protowire.AppendVarint(nil, value.Uint()), protowire.VarintType, nil
	case protoreflect.Sint32Kind, protoreflect.Sint64Kind:
		return protowire.AppendVarint(nil, protowire.EncodeZigZag(value.Int())), protowire.VarintType, nil
	case protoreflect.Fixed32Kind:
		return binary.LittleEndian.AppendUint32(nil, uint32(value.Uint())), protowire.Fixed32Type, nil
	case protoreflect.Sfixed32Kind:
		return binary.LittleEndian.AppendUint32(nil, uint32(value.Int())), protowire.Fixed32Type, nil
	case protoreflect.Fixed64Kind:
		return binary.LittleEndian.AppendUint64(nil, value.Uint()), protowire.Fixed64Type, nil
	case protoreflect.Sfixed64Kind:
		return binary.LittleEndian.AppendUint64(nil, uint64(value.Int())), protowire.Fixed64Type, nil
	case protoreflect.FloatKind:
		return binary.LittleEndian.AppendUint32(nil, math.Float32bits(float32(value.Float()))), protowire.Fixed32Type, nil
	case protoreflect.DoubleKind:
		return binary.LittleEndian.AppendUint64(nil, math.Float64bits(value.Float())), protowire.Fixed64Type, nil
	}
	return nil, 0, errors.New("场景索引包含不支持的协议字段")
}
