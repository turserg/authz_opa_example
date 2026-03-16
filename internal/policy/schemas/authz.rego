package authz

import rego.v1

default allow := false

entities_by_domain := object.get(data.entity, input.domain, {})
entities_by_type := object.get(entities_by_domain, input.resource.type, {})
checklist := object.get(entities_by_type, input.resource.id, null) if {
	input.resource.type == "checklist"
}

checklist_exists if {
	checklist != null
}

allow if {
	input.subject == "admin"
}

allow if {
	ext.is_service_account(input.subject)
}

allow if {
	input.action == "read"
	input.resource.type == "checklist"
	checklist.members[_] == input.subject
}

allow if {
	input.resource.type == "checklist"
	checklist.author == input.subject
}

reason := "subject is admin" if {
	input.subject == "admin"
} else := "subject is service account" if {
	ext.is_service_account(input.subject)
} else := "entity not found" if {
	input.resource.type == "checklist"
	not checklist_exists
} else := "subject is checklist author" if {
	input.resource.type == "checklist"
	checklist.author == input.subject
} else := "subject is checklist member" if {
	input.action == "read"
	input.resource.type == "checklist"
	checklist.members[_] == input.subject
} else := "permission denied"
