// Package json helper for marshaling unmarshaling writing etc USELESS ABS BASICALLY
package json

type JSONResponse struct {
	body   string //there might be way even without package to have it already be in more refined form (could make helper at least)
	status int
} //name is stupid and i dont even know if needs to reside here
