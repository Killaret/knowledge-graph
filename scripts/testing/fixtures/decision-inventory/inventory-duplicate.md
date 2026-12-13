# Fixture inventory

| ID | service | layer | file/function/route | entry condition | outcomes | event | level | durable | areas | data policy |
|---|---|---|---|---|---|---|---|---|---|---|
| DP-001 | backend | interfaces | `fixture.go: Login` | success | accepted | `auth.login.succeeded` | info | yes | O9 | ids only |
| DP-002 | backend | interfaces | `fixture.go: Login2` | success | accepted | `auth.login.succeeded` | info | yes | O9 | ids only |
