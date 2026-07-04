// Package error contains experimental error type sketches. Not used in production — see notes.md.
package error

// IDEAS HERE, I DONT THINK THIS WILL EXIST IN FINAL PRODUCT

// HERE PLACEHOLDERS FOR ERRER RETURNING HANDLERS THAT ARE READY TO REPLACE

// GO HTTP PACKAGE IS NOT ANSWERING JSON

//idea is to map json messages for client and still be able to print more specific errors
/*type ApiError struct {
	Status int
	// will have info about how request failed for client
	// could be any so would work with maps for json etc
	Messages []string
	Err      string
}

func (e ApiError) Error() string {
	return e.Err
}

func NewApiError(status int, err error, messages ...string) ApiError {
	return ApiError{
		Status:   status,
		Messages: messages,
		Err:      err.Error(),
	}
}*/

// could also do specific error functions that log the error and then send message forward to middleware
// i dont like this, i think first idea would be better when wanting better json responses
// also would need to pass logger here
// these style functions could be made for specific errors in the first example with slice, any, map, whatever
// also i think the specific funcs could be made in the internal package itself, not here
//func InvalidJSON(err error) ApiError {
//	slog.Error("invalid json", "err", err)
//	return NewApiError(http.StatusBadRequest, fmt.Errorf("invalid JSON in request body"))
//}

//also option, something like
//var (
//	ErrInvalidJSON = errors.New("invalid JSON")
//)

type ApiError struct {
	Status int
	Err    string
}

func (e ApiError) Error() string {
	return e.Err
}

func NewApiError(status int, err error) ApiError {
	return ApiError{
		Status: status,
		Err:    err.Error(),
	}
}

// dont know where these will be yet
// error method for this will return the wrapped error string
type GroupError struct {
	Status  int
	Err     string
	Details string
}

func (e *GroupError) Error() string {
	return e.Err
}

func NewError(status int, message string, details string) *GroupError {
	return &GroupError{
		Status:  status,
		Err:     message,
		Details: details,
	}
}

// could also
type AppError struct {
	// err from lib functions
	LibErr error
	// our own errors/details
	SvcErr error
	// status/details?
}