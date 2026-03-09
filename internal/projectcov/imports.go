package projectcov

import (
	_ "authz/gen/authz/v1"
	_ "authz/internal/app"
	_ "authz/internal/authz"
	_ "authz/internal/config"
	_ "authz/internal/entitiesync"
	_ "authz/internal/policy"
	_ "authz/internal/server"
	_ "authz/internal/storage/manager"
	_ "authz/internal/storage/opastore"
	_ "authz/internal/storage/postgres"
)
