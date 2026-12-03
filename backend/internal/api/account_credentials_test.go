package api_test

import "testing"

// Security review M1: users:manage alone cannot take over someone who may do more (an admin): their password and
// email need roles:manage, or every permission they hold. Someone they cover (an end user) they still manage.
func TestUserManagersCannotTakeOverSomeoneWhoMayDoMore(t *testing.T) {
	h, pool := setup(t)
	admin := newActor(t, h, pool, "credential-admin@x.test", "admin")
	manager := newActor(t, h, pool, "credential-manager@x.test", "end_user")
	target := newActor(t, h, pool, "credential-target@x.test", "end_user")
	customRole(t, h, pool, admin, "people-manager", manager, "users:manage")

	adminPath := "/api/v1/users/" + admin.id
	expect(t, manager.do(h, "PUT", adminPath+"/password", `{"password":"fixture-password"}`), 403, "reset an admin's password")
	expect(t, manager.do(h, "PATCH", adminPath, `{"email":"different@x.test"}`), 403, "change an admin's email")

	path := "/api/v1/users/" + target.id
	expect(t, manager.do(h, "PUT", path+"/password", `{"password":"fixture-password"}`), 204, "reset an end user's password")
	expect(t, manager.do(h, "PATCH", path, `{"email":"moved@x.test"}`), 200, "change an end user's email")
	expect(t, manager.do(h, "PATCH", path, `{"name":"Updated name"}`), 200, "change profile name")
	expect(t, admin.do(h, "PATCH", path, `{"email":"updated@x.test"}`), 200, "administrator changes email")
	expect(t, admin.do(h, "PUT", path+"/password", `{"password":"fixture-password"}`), 204, "administrator resets password")
}
