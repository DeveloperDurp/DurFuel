package auth

// Repositories documents the repository contract needed by the future store
// package. SQL adapters must persist only these records and preserve owner
// predicates at every private lookup or mutation.
//
// UserStore loads a normalized email and Argon2id PHC string. TokenStore uses
// the SHA-256 digest as its lookup key and atomically marks a token used.
// SessionStore uses the SHA-256 digest as its lookup key, atomically rotates
// sessions, and revokes sessions. No method accepts or returns a raw password
// or secret.
type Repositories struct {
	Users    UserStore
	Tokens   TokenStore
	Sessions SessionStore
}
