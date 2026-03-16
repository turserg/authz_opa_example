package policy

import (
	"strings"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/rego"
	"github.com/open-policy-agent/opa/v1/types"
)

var serviceAccountBuiltinDecl = &rego.Function{
	Name: "ext.is_service_account",
	Decl: types.NewFunction(
		types.Args(types.S),
		types.B,
	),
}

func builtinOptions() []func(*rego.Rego) {
	return []func(*rego.Rego){
		rego.Function1(serviceAccountBuiltinDecl, func(_ rego.BuiltinContext, subject *ast.Term) (*ast.Term, error) {
			value, ok := subject.Value.(ast.String)
			if !ok {
				return nil, nil
			}

			return ast.BooleanTerm(strings.HasPrefix(string(value), "svc:")), nil
		}),
	}
}
