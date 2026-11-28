// Package backup holds what the application's backup and restore have in common.
package backup

import "errors"

// ErrInvalid means the file offered for a restore is not an intact Quri database.
var ErrInvalid = errors.New("el archivo no es una copia válida de Quri")
