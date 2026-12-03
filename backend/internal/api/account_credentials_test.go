package api_test

import "testing"

func TestUserManagersNeedRolesManageToChangeAnotherUsersCredentials(t *testing.T) {
	h, pool := setup(t)
	admin := newActor(t, h, pool, "credential-admin@x.test", "admin")
	manager := newActor(t, h, pool, "credential-manager@x.test", "end_user")
	target := newActor(t, h, pool, "credential-target@x.test", "end_user")
	customRole(t, h, pool, admin, "people-manager", manager, "users:manage")

	for _, a := range []actor{admin, target} {
		path := "/api/v1/users/" + a.id
		expect(t, manager.do(h, "PUT", path+"/password", `{"password":"fixture-password"}`), 403, "reset another password")
		expect(t, manager.do(h, "PATCH", path, `{"email":"different@x.test"}`), 403, "change another email")
	}
	path := "/api/v1/users/" + target.id
	expect(t, manager.do(h, "PATCH", path, `{"name":"Updated name"}`), 200, "change profile name")
	expect(t, admin.do(h, "PATCH", path, `{"email":"updated@x.test"}`), 200, "administrator changes email")
	expect(t, admin.do(h, "PUT", path+"/password", `{"password":"fixture-password"}`), 204, "administrator resets password")
}
