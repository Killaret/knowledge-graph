# Fixture inventory

| ID | service | layer | file/function/route | entry condition | outcomes | event | level | durable | areas | data policy |
|---|---|---|---|---|---|---|---|---|---|---|
| DP-001 | backend | interfaces | `fixture.go: Login` | success | accepted | `auth.login.succeeded` | info | yes | O9 | ids only |
| DP-002 | worker | worker | `fixture.go: Work` | failure | rejected | `worker.task.failed` | error | yes | O10,O12 | ids only |
