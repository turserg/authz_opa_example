package authz

import rego.v1

default allow := false

allow if {
	input.subject == "admin"
}

allow if {
	input.action == "read"
	startswith(input.resource, "public:")
}

reason := "subject has administrator access" if {
	input.subject == "admin"
} else := "public resource is readable" if {
	input.action == "read"
	startswith(input.resource, "public:")
} else := "permission denied"
