package mailoauth

import "crypto/rand"

func cryptoRandRead(value []byte) (int, error) {
	return rand.Read(value)
}
