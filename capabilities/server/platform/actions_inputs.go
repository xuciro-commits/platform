package platform

import (
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/values"
)

func CheckInputs(fields []Field) error {
	decls := make([]values.InputDeclaration, len(fields))
	for i, f := range fields {
		decls[i] = values.InputDeclaration{
			Name: f.Name, Type: f.Type, Group: f.Group,
			Dimension: f.Dimension, UnitRef: f.UnitRef,
			Constraints: f.Constraints, Range: f.Range,
		}
	}
	return values.CheckInputDeclarations(decls)
}

func (c Caller) RefuseFields(issues []FieldIssue) *Error {
	err := Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Correct the highlighted fields.")
	if c.inputRefused != nil {
		c.inputRefused(err, issues)
	}
	if c.rt != nil {
		c.rt.InputRefused(err, issues)
	}
	return err
}
