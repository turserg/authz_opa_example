package authz

import rego.v1

default allow := false

attrs := object.get(input.entity, "attributes", {})

author_subject := object.get(attrs, "author", object.get(attrs, "author_subject", ""))

members := object.get(attrs, "members", [])

allowed_subjects_by_action := object.get(attrs, "allowed_subjects", {})

allowed_subjects_for_action := object.get(allowed_subjects_by_action, input.action, [])

allow if {
	input.subject == "admin"
}

allow if {
	input.subject == author_subject
}

allow if {
	input.subject in allowed_subjects_for_action
}

allow if {
	input.action == "read"
	input.subject in members
}

reason := "subject is entity author" if {
	input.subject == author_subject
} else := "subject is admin" if {
	input.subject == "admin"
} else := "subject has direct permission" if {
	input.subject in allowed_subjects_for_action
} else := "subject is checklist member" if {
	input.action == "read"
	input.subject in members
} else := "permission denied"
