package backend

import (
	"encoding/json"
	"errors"

	"github.com/martes/modkeeper/backend/models"
)

// Error preserves the current implementation SError wire representation: {code, data}.
type Error = models.Error

func failure(code string, data any) *Error { return models.Fail(code, data) }

// MarshalError preserves coded payloads and maps uncoded errors to Unexpected.
func MarshalError(err error) []byte {
	if err == nil {
		return nil
	}
	var coded *models.Error
	if !errors.As(err, &coded) {
		coded = models.Fail(models.Unexpected, err.Error())
	}
	payload, marshalErr := json.Marshal(coded)
	if marshalErr != nil {
		return nil
	}
	return payload
}
