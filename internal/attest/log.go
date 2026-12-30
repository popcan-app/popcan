package attest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math/bits"
	"strconv"
	"strings"
	"time"
)

const maxHashes = 64

type logEntry struct {
	Index int64 `json:"logIndex,string"`
	Log   struct {
		ID []byte `json:"keyId"`
	} `json:"logId"`
	Kind struct {
		Kind    string `json:"kind"`
		Version string `json:"version"`
	} `json:"kindVersion"`
	Time    int64 `json:"integratedTime,string"`
	Promise struct {
		Signed []byte `json:"signedEntryTimestamp"`
	} `json:"inclusionPromise"`
	Proof struct {
		Index      int64    `json:"logIndex,string"`
		Root       []byte   `json:"rootHash"`
		Size       int64    `json:"treeSize,string"`
		Hashes     [][]byte `json:"hashes"`
		Checkpoint struct {
			Envelope string `json:"envelope"`
		} `json:"checkpoint"`
	} `json:"inclusionProof"`
	Body []byte `json:"canonicalizedBody"`
}

// holds says that the log's entry is about this signature and no other.
func (e logEntry) holds(cert *x509.Certificate, payload, sig []byte) error {
	var body struct {
		Kind    string `json:"kind"`
		Version string `json:"apiVersion"`
		Spec    struct {
			Payload struct {
				Algorithm string `json:"algorithm"`
				Value     string `json:"value"`
			} `json:"payloadHash"`
			Signatures []struct {
				Signature []byte `json:"signature"`
				Verifier  []byte `json:"verifier"`
			} `json:"signatures"`
		} `json:"spec"`
	}
	if json.Unmarshal(e.Body, &body) != nil || body.Kind != "dsse" || body.Version != "0.0.1" || e.Kind.Kind != body.Kind || e.Kind.Version != body.Version {
		return refuse("its log is of a kind this version does not know")
	}
	sum := sha256.Sum256(payload)
	s := body.Spec
	if s.Payload.Algorithm != "sha256" || s.Payload.Value != hex.EncodeToString(sum[:]) || len(s.Signatures) != 1 ||
		!bytes.Equal(s.Signatures[0].Signature, sig) || !samePEM(s.Signatures[0].Verifier, cert) {
		return refuse("the log has another one")
	}
	return nil
}

// logged is when the public log took the entry. The log signs that time, and the tree the entry is in.
func (r *trust) logged(e logEntry) (time.Time, error) {
	at := time.Unix(e.Time, 0)
	key := find(r.logs, e.Log.ID, at)
	if key == nil {
		return time.Time{}, refuse("its log is unknown to this version")
	}
	promise, err := json.Marshal(struct {
		Body  []byte `json:"body"`
		Time  int64  `json:"integratedTime"`
		ID    string `json:"logID"`
		Index int64  `json:"logIndex"`
	}{e.Body, e.Time, hex.EncodeToString(e.Log.ID), e.Index})
	if err != nil {
		return time.Time{}, refuse("it cannot be read")
	}
	sum := sha256.Sum256(promise)
	if !ecdsa.VerifyASN1(key, sum[:], e.Promise.Signed) {
		return time.Time{}, refuse("the log did not sign its time")
	}
	p := e.Proof
	if !included(sha256.Sum256(append([]byte{0}, e.Body...)), p.Index, p.Size, p.Hashes, p.Root) || !stands(key, e.Log.ID, p.Checkpoint.Envelope, p.Size, p.Root) {
		return time.Time{}, refuse("it is not in the log")
	}
	return at, nil
}

// included follows RFC 9162, 2.1.3.2.
func included(leaf [sha256.Size]byte, index, size int64, path [][]byte, root []byte) bool {
	if index < 0 || index >= size || len(path) > maxHashes {
		return false
	}
	inner := bits.Len64(uint64(index) ^ uint64(size-1))
	if len(path) != inner+bits.OnesCount64(uint64(index)>>inner) {
		return false
	}
	at := leaf[:]
	for i, h := range path {
		if len(h) != sha256.Size {
			return false
		}
		if i < inner && index>>i&1 == 0 {
			at = node(at, h)
		} else {
			at = node(h, at)
		}
	}
	return bytes.Equal(at, root)
}

func node(left, right []byte) []byte {
	sum := sha256.Sum256(bytes.Join([][]byte{{1}, left, right}, nil))
	return sum[:]
}

// stands says that the log signed this root of its tree, in a note of the form of Go's checksum database.
func stands(key *ecdsa.PublicKey, id []byte, note string, size int64, root []byte) bool {
	text, signatures, ok := strings.Cut(note, "\n\n")
	lines := strings.Split(text, "\n")
	if !ok || len(id) < 4 || len(lines) < 3 || lines[1] != strconv.FormatInt(size, 10) || lines[2] != base64.StdEncoding.EncodeToString(root) {
		return false
	}
	sum := sha256.Sum256([]byte(text + "\n"))
	for line := range strings.Lines(signatures) {
		words := strings.Fields(line)
		if len(words) != 3 || words[0] != "—" {
			continue
		}
		if s := unbase64(words[2]); len(s) > 4 && bytes.Equal(s[:4], id[:4]) && ecdsa.VerifyASN1(key, sum[:], s[4:]) {
			return true
		}
	}
	return false
}
