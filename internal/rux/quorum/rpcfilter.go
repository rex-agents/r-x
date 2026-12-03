package quorum

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"

	"github.com/hashicorp/go-msgpack/v2/codec"
	"github.com/hashicorp/raft"
)

// raft's RPC types on the wire (net_transport.go): a type byte, then the msgpack request.
const (
	rpcAppendEntries byte = iota
	rpcRequestVote
	rpcInstallSnapshot
	rpcTimeoutNow
	rpcRequestPreVote
)

// rpcPeek is the part of a raft request the binding checks. raft's requests embed RPCHeader,
// which msgpack inlines, so its fields decode here from any of them; InstallSnapshot also has
// the size of the snapshot data that follows the request.
type rpcPeek struct {
	raft.RPCHeader
	Size int64
}

// rpcConn is an incoming raft connection that passes each request on to the transport only
// after check has accepted its header: the server ID and address it claims must be the member
// that authenticated the connection. Responses (writes) go out unchanged.
type rpcConn struct {
	net.Conn
	br      *bufio.Reader
	check   func(typ byte, h raft.RPCHeader) error
	pending []byte // the current request's bytes, checked, not yet read by the transport
	raw     int64  // snapshot bytes after an InstallSnapshot request, passed through as they are
	err     error
}

func newRPCConn(c net.Conn, check func(typ byte, h raft.RPCHeader) error) *rpcConn {
	return &rpcConn{Conn: c, br: bufio.NewReaderSize(c, 64<<10), check: check}
}

func (c *rpcConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(c.pending) == 0 && c.raw == 0 {
		if c.err != nil {
			return 0, c.err
		}
		if err := c.next(); err != nil {
			c.err = err
			return 0, err
		}
	}
	if len(c.pending) > 0 {
		n := copy(p, c.pending)
		c.pending = c.pending[n:]
		return n, nil
	}
	if int64(len(p)) > c.raw {
		p = p[:c.raw]
	}
	n, err := c.br.Read(p)
	c.raw -= int64(n)
	return n, err
}

// errRPCIdentity is a request whose header doesn't name the member on the connection.
var errRPCIdentity = errors.New("raft request from a server other than the authenticated member")

func (c *rpcConn) next() error {
	typ, err := c.br.ReadByte()
	if err != nil {
		return err
	}
	switch typ {
	case rpcAppendEntries, rpcRequestVote, rpcInstallSnapshot, rpcTimeoutNow, rpcRequestPreVote:
	default:
		return fmt.Errorf("unknown raft request type %d", typ)
	}
	rec := &recordReader{r: c.br, buf: []byte{typ}}
	var h rpcPeek
	if err := codec.NewDecoder(rec, &codec.MsgpackHandle{}).Decode(&h); err != nil {
		return err
	}
	if err := c.check(typ, h.RPCHeader); err != nil {
		return err
	}
	if typ == rpcInstallSnapshot {
		if h.Size < 0 {
			return errors.New("bad snapshot size")
		}
		c.raw = h.Size
	}
	c.pending = rec.buf
	return nil
}

// recordReader keeps a copy of what the decoder reads. It isn't an io.ByteScanner, so the
// decoder reads exactly the bytes of one request and nothing of the next.
type recordReader struct {
	r   io.Reader
	buf []byte
}

func (r *recordReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.buf = append(r.buf, p[:n]...)
	return n, err
}
