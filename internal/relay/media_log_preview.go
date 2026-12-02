package relay

import "bytes"

const (
	maxMediaPreviewJSON   = 48 << 10
	maxMediaPreviewString = 4 << 10
)

// mediaJSONPreview keeps JSON structure while replacing oversized strings.
// In particular, parsing image metadata does not require buffering a base64 image.
type mediaJSONPreview struct {
	data        []byte
	stringStart int
	inString    bool
	escaped     bool
	omitted     bool
	overflow    bool
}

func (p *mediaJSONPreview) write(data []byte) {
	for len(data) > 0 && !p.overflow {
		if !p.inString {
			i := bytes.IndexByte(data, '"')
			if i < 0 {
				p.append(data)
				return
			}
			p.append(data[:i+1])
			p.stringStart = len(p.data)
			p.inString = true
			data = data[i+1:]
			continue
		}
		if p.escaped {
			p.appendString(data[:1])
			p.escaped = false
			data = data[1:]
			continue
		}
		i := bytes.IndexAny(data, "\\\"")
		if i < 0 {
			p.appendString(data)
			return
		}
		p.appendString(data[:i])
		if data[i] == '\\' {
			p.appendString(data[i : i+1])
			p.escaped = true
		} else {
			p.append(data[i : i+1])
			p.inString = false
			p.omitted = false
		}
		data = data[i+1:]
	}
}

func (p *mediaJSONPreview) appendString(data []byte) {
	if p.omitted {
		return
	}
	if len(p.data)-p.stringStart+len(data) > maxMediaPreviewString {
		p.data = p.data[:p.stringStart]
		p.append([]byte("[long value omitted]"))
		p.omitted = true
		return
	}
	p.append(data)
}

func (p *mediaJSONPreview) append(data []byte) {
	if p.overflow || len(p.data)+len(data) > maxMediaPreviewJSON {
		p.overflow = true
		return
	}
	p.data = append(p.data, data...)
}

func (p *mediaJSONPreview) result() []byte {
	if p.overflow || p.inString {
		return nil
	}
	return p.data
}

func (p *mediaJSONPreview) reset() {
	*p = mediaJSONPreview{data: p.data[:0]}
}

// mediaSSEPreview extracts data lines without buffering the wire event. This
// keeps the forwarding writer independent of the size of partial image events.
type mediaSSEPreview struct {
	json     mediaJSONPreview
	prefix   [5]byte
	prefixN  int
	lineData bool
	onEvent  func([]byte)
}

func (p *mediaSSEPreview) write(data []byte) {
	for len(data) > 0 {
		line, rest, lineEnd := bytes.Cut(data, []byte{'\n'})
		p.writeLine(line)
		if !lineEnd {
			return
		}
		if p.prefixN == 0 {
			p.finish()
		} else if p.lineData {
			p.json.write([]byte{'\n'})
		}
		p.prefixN = 0
		p.lineData = false
		data = rest
	}
}

func (p *mediaSSEPreview) writeLine(data []byte) {
	// A CR-only fragment can be the end of a blank CRLF line.
	if p.prefixN == 0 && bytes.Equal(data, []byte{'\r'}) {
		return
	}
	if p.prefixN < len(p.prefix) {
		n := copy(p.prefix[p.prefixN:], data)
		p.prefixN += n
		data = data[n:]
		p.lineData = p.prefixN == len(p.prefix) && string(p.prefix[:]) == "data:"
	}
	if p.lineData {
		p.json.write(data)
	}
}

func (p *mediaSSEPreview) finish() {
	if data := p.json.result(); len(data) > 0 {
		p.onEvent(data)
	}
	p.json.reset()
}
