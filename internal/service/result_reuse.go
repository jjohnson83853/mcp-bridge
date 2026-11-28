package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash"
	"io"
)

type resultInvocationIdentity struct {
	serverID        string
	toolName        string
	catalogRevision string
	arguments       []byte
	result          []byte
	cachedKey       string
	keyCached       bool
}

func (i *resultInvocationIdentity) key() string {
	if i.keyCached {
		return i.cachedKey
	}

	hasher := sha256.New()
	var length [8]byte
	writeInvocationIdentityString(hasher, &length, i.serverID)
	writeInvocationIdentityString(hasher, &length, i.toolName)
	writeInvocationIdentityString(hasher, &length, i.catalogRevision)
	writeInvocationIdentityComponent(hasher, &length, i.arguments)
	writeInvocationIdentityComponent(hasher, &length, i.result)

	var digest [sha256.Size]byte
	hasher.Sum(digest[:0])
	i.cachedKey = hex.EncodeToString(digest[:])
	i.keyCached = true
	return i.cachedKey
}

func writeInvocationIdentityString(hasher hash.Hash, length *[8]byte, value string) {
	binary.BigEndian.PutUint64(length[:], uint64(len(value)))
	_, _ = hasher.Write(length[:])
	_, _ = io.WriteString(hasher, value)
}

func writeInvocationIdentityComponent(hasher hash.Hash, length *[8]byte, value []byte) {
	binary.BigEndian.PutUint64(length[:], uint64(len(value)))
	_, _ = hasher.Write(length[:])
	_, _ = hasher.Write(value)
}

func canonicalArgumentBytes(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return []byte(`{}`)
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()

	var value any
	if err := decoder.Decode(&value); err != nil {
		return raw
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return raw
	}

	canonical, err := json.Marshal(value)
	if err != nil {
		return raw
	}
	return canonical
}
