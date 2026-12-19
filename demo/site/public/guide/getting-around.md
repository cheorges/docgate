---
description: Branch addresses and the two parts of the docs.
---

# Getting around

Every branch has its own address: `/main/public/` for the branch `main`, `/feature-login/public/` for
`feature/login`. The demo uploads the branch `main`.

Each branch has two parts:

| Part | Address | Who reads it |
|---|---|---|
| public | `/main/public/` | anyone |
| private | `/main/private/` | the GitHub accounts in `ALLOWED_USERS` |

In the demo, a GitHub mock stands in for GitHub. Sign in as **demo-reader** to read the private part; **demo-visitor**
gets docgate's page with the account number to send to the owner.
