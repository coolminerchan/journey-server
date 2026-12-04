package resumable

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"strconv"
)

const maxGameHeader = 256
const maxVerifyBody = 8192

func newSecret() (string, error) {
	var b [32]byte
	_, err := rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:]), err
}
func secretValid(s string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil && len(b) == 32 && len(s) == 43
}
func uidValid(s string) bool {
	n, err := strconv.ParseUint(s, 10, 32)
	return err == nil && n != 0 && strconv.FormatUint(n, 10) == s
}

type protoField struct {
	number, kind uint64
	value        uint64
	data, raw    []byte
}

func fields(data []byte) ([]protoField, error) {
	var result []protoField
	for len(data) > 0 {
		original := data
		tag, n := binary.Uvarint(data)
		if n <= 0 || tag>>3 == 0 || tag>>3 > 1<<29-1 {
			return nil, errors.New("invalid game frame")
		}
		data = data[n:]
		f := protoField{number: tag >> 3, kind: tag & 7}
		switch f.kind {
		case 0:
			f.value, n = binary.Uvarint(data)
			if n <= 0 {
				return nil, errors.New("invalid game frame")
			}
			data = data[n:]
		case 2:
			length, count := binary.Uvarint(data)
			if count <= 0 || length > uint64(len(data)-count) {
				return nil, errors.New("invalid game frame")
			}
			data = data[count:]
			f.data = data[:length]
			data = data[length:]
		case 1:
			if len(data) < 8 {
				return nil, io.ErrUnexpectedEOF
			}
			data = data[8:]
		case 5:
			if len(data) < 4 {
				return nil, io.ErrUnexpectedEOF
			}
			data = data[4:]
		default:
			return nil, errors.New("unsupported game frame")
		}
		f.raw = original[:len(original)-len(data)]
		result = append(result, f)
	}
	return result, nil
}

func verifyFrameSize(prefix []byte) (int, error) {
	if len(prefix) < 2 {
		return 0, nil
	}
	n := int(binary.BigEndian.Uint16(prefix))
	if n < 1 || n > maxGameHeader {
		return 0, errors.New("invalid game header")
	}
	if len(prefix) < 2+n {
		return 0, nil
	}
	f, err := fields(prefix[2 : 2+n])
	if err != nil {
		return 0, err
	}
	var command, size, flag uint64
	seen := map[uint64]bool{}
	for _, v := range f {
		if v.number == 2 || v.number == 3 || v.number == 4 {
			if seen[v.number] || v.kind != 0 {
				return 0, errors.New("ambiguous game header")
			}
			seen[v.number] = true
		}
		switch v.number {
		case 2:
			command = v.value
		case 3:
			flag = v.value
		case 4:
			size = v.value
		}
	}
	if command != 1001 || flag != 0 || size < 1 || size > maxVerifyBody {
		return 0, errors.New("expected game authentication")
	}
	return 2 + n + int(size), nil
}

func validateVerify(frame []byte, uid, bootstrap string) error {
	n, err := verifyFrameSize(frame)
	if err != nil {
		return err
	}
	if n == 0 || len(frame) != n {
		return errors.New("incomplete game authentication")
	}
	h := int(binary.BigEndian.Uint16(frame))
	body, err := fields(frame[2+h:])
	if err != nil {
		return err
	}
	var gotUID, token []byte
	seenUID, seenToken := false, false
	for _, f := range body {
		switch f.number {
		case 2:
			if seenUID || f.kind != 2 {
				return errors.New("ambiguous game identity")
			}
			seenUID = true
			gotUID = f.data
		case 3:
			if seenToken || f.kind != 2 {
				return errors.New("ambiguous game credential")
			}
			seenToken = true
			token = f.data
		}
	}
	if !seenUID || !seenToken || string(gotUID) != uid || !secretValid(string(token)) {
		return errors.New("wrong game identity")
	}
	if bootstrap != "" && subtle.ConstantTimeCompare(token, []byte(bootstrap)) != 1 {
		return errors.New("wrong game launch credential")
	}
	return nil
}

func readVerify(r io.Reader, uid, bootstrap string) ([]byte, error) {
	var pre [2]byte
	if _, err := io.ReadFull(r, pre[:]); err != nil {
		return nil, err
	}
	h := int(binary.BigEndian.Uint16(pre[:]))
	if h < 1 || h > maxGameHeader {
		return nil, errors.New("invalid game header")
	}
	frame := append([]byte(nil), pre[:]...)
	header := make([]byte, h)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, err
	}
	frame = append(frame, header...)
	size, err := verifyFrameSize(frame)
	if err != nil {
		return nil, err
	}
	body := make([]byte, size-len(frame))
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	frame = append(frame, body...)
	return frame, validateVerify(frame, uid, bootstrap)
}

func replaceVerifyToken(frame []byte, uid, token string) ([]byte, error) {
	if !secretValid(token) {
		return nil, errors.New("invalid delegated credential")
	}
	if err := validateVerify(frame, uid, ""); err != nil {
		return nil, err
	}
	h := int(binary.BigEndian.Uint16(frame))
	body, _ := fields(frame[2+h:])
	result := append([]byte(nil), frame[:2+h]...)
	for _, f := range body {
		if f.number == 3 {
			result = binary.AppendUvarint(result, 3<<3|2)
			result = binary.AppendUvarint(result, uint64(len(token)))
			result = append(result, token...)
		} else {
			result = append(result, f.raw...)
		}
	}
	if len(result) != len(frame) {
		return nil, errors.New("game authentication size changed")
	}
	return result, nil
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if n > 0 {
			data = data[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

// firstVerifyWriter preserves the original byte offsets, delegates the pinned
// transport UID exactly once, and never lets an authenticated transport tunnel
// a different game account. Its destination is supplied by the fixed server.
type firstVerifyWriter struct {
	uid    string
	prefix bytes.Buffer
	writer io.Writer
	open   func([]byte) (io.Writer, error)
}

func (w *firstVerifyWriter) Write(p []byte) (int, error) {
	if w.writer != nil {
		return w.writer.Write(p)
	}
	if w.prefix.Len()+len(p) > maxVerifyBody+maxGameHeader+2+chunkSize {
		return 0, errors.New("game authentication too large")
	}
	w.prefix.Write(p)
	data := w.prefix.Bytes()
	size, err := verifyFrameSize(data)
	if err != nil {
		return 0, err
	}
	if size == 0 || len(data) < size {
		return len(p), nil
	}
	if err := validateVerify(data[:size], w.uid, ""); err != nil {
		return 0, err
	}
	w.writer, err = w.open(data[:size])
	if err != nil {
		return 0, err
	}
	if err = writeAll(w.writer, data[size:]); err != nil {
		return 0, err
	}
	w.prefix.Reset()
	return len(p), nil
}
