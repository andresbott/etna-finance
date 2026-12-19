package csvimport

type ValidationError string

func (v ValidationError) Error() string {
	return string(v)
}
