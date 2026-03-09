package authz

import rego.v1

default allow := false

author_subject := object.get(input.entity.attributes, "author_subject", "")

allowed_subjects_by_action := object.get(input.entity.attributes, "allowed_subjects", {})

allowed_subjects_for_action := object.get(allowed_subjects_by_action, input.action, [])

allow if {
	input.subject == author_subject
}

allow if {
	input.subject in allowed_subjects_for_action
}

reason := "subject is entity author" if {
	input.subject == author_subject
} else := "subject has direct permission" if {
	input.subject in allowed_subjects_for_action
} else := "permission denied"
