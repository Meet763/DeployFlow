# Secure company AI assistant — product and technical blueprint

Last updated: 13 December 2026

## 1. Purpose and decision status

This document captures the product idea and design discussed so far. It is a planning reference, not an implementation record.

**Confirmed by the project owner**

- Build a web application for one company with different teams and roles.
- Provide company knowledge to an AI assistant that employees can search and question.
- Authenticate users and authorize access so people see only information they are permitted to access.
- Keep the AI read-only in the first release. It may search and answer questions, but cannot change records.
- Add security tags and contextual policies. A word associated with a sensitive topic can appear in a harmless question. The system should allow the harmless question while protecting restricted information.

**Proposed and still subject to review**

- Working name: KnowledgeVault AI.
- Use retrieval-augmented generation (RAG), an existing language model, and a company-managed knowledge base.
- Start with document, section, department, role, and contextual tag controls.
- Use the technology stack, screens, roles, release phases, and targets below.

**Questions still open**

- Which document types, departments, languages, and sensitivity categories must launch first?
- Can confidential text leave company infrastructure for hosted AI or embedding services?
- Who may upload, classify, approve, and publish documents?
- Who may grant access to each information category, and when does access expire?
- How long should files, chat history, audit records, and backups be retained?
- What team, budget, hosting environment, launch date, and expected usage are available?

## 2. Product brief

Company information is often spread across policies, manuals, project documents, spreadsheets, and internal systems. Employees spend time finding the right answer, while sensitive information requires careful access control.

The proposed product gives employees a web-based AI assistant that answers questions from current, authorized company information and cites the source. Administrators manage people, knowledge, permissions, and security policy. The first release is read-only for the AI. Future releases may add agents that propose and perform actions under separate authorization and approval rules.

An initial success scenario is an employee asking about leave policy and receiving a cited answer, while the same employee is unable to retrieve another person's salary, even through synonyms, follow-up questions, document search, or chat history.

## 3. How company knowledge becomes available to AI

RAG retrieves relevant company information at question time and supplies it to a language model to form an answer. Uploading a new policy or replacing an old version updates the searchable knowledge after processing and publication. It does not require retraining the language model for every update.

| Term | Meaning in this product |
| --- | --- |
| Language model | Generates an answer from the question and supplied evidence. |
| Chunk | A smaller section of a document used for search. |
| Embedding | A numeric representation used to find related meanings. |
| Vector search | Finds related chunks using embeddings. |
| Hybrid search | Combines meaning-based search with keyword search. |
| RAG | Retrieves approved company information before the language model answers. |
| AI agent | A future component that uses explicitly permitted tools to perform tasks. |

RAG is appropriate for changing company knowledge, source references, and permission-aware retrieval. Fine-tuning could later help with specialized output style or tasks. Training a model from scratch is outside the proposed initial scope.

```mermaid
flowchart LR
  U[Authorized upload] --> V[Validate and extract]
  V --> C[Create sections and attach permissions]
  C --> E[Generate embeddings]
  E --> P[Review and publish]
  P --> K[(Knowledge and search index)]
  Q[Employee question] --> A[Authenticate and authorize]
  A --> R[Search permitted sections]
  K --> R
  R --> L[Language model]
  L --> O[Check answer and references]
  O --> X[Answer with sources]
```

## 4. Users and proposed roles

| Role | Main responsibility |
| --- | --- |
| Employee | Ask questions and read permitted answers and sources. |
| Knowledge manager | Upload and maintain knowledge within an assigned scope. |
| Department manager | Manage department knowledge or access if delegated. |
| Platform administrator | Manage application configuration and accounts. |
| Security administrator | Manage access policy and investigate security events. |
| Auditor | Inspect authorized audit records. |
| Guest or intern | Access explicitly assigned information, potentially with an expiry. |

One person can hold more than one role. Platform administration should not automatically grant access to all confidential document contents. The final role list and authority to grant access remain open policy decisions.

## 5. Authentication and authorization

Authentication establishes who the user is. Proposed options include company identity provider login, invited accounts, multifactor authentication, secure sessions, account disablement, and session revocation. Administrators and other privileged users should use multifactor authentication.

Authorization determines what the user may do with a resource. Proposed permissions are below.

| Permission | Meaning |
| --- | --- |
| Discover | List the resource or see its name. |
| AI search | Use its content to answer questions. |
| Preview | Open it inside the app. |
| Download | Obtain the original file. |
| Upload | Add a document in an assigned collection. |
| Edit | Change permitted content or metadata. |
| Delete | Remove a permitted resource. |
| Share | Grant delegated access. |
| Manage | Change resource permissions. |

These are separate permissions. For example, AI search access does not automatically include download access. However, an AI answer may reveal information from an otherwise non-downloadable source, so sensitive output also needs policy checks.

Effective access can depend on role, department, team, project membership, document ownership, explicit grants, classification, expiry, and the requested action. Deny by default. An explicit restriction or missing mandatory condition blocks access. Evaluate current permissions on each protected request, including search, preview, citation opening, chat history, and download. A user cannot grant access by changing request parameters or selecting a different assistant.

### Example access matrix

| Information | General employee | HR payroll team | Finance team | Engineering team |
| --- | --- | --- | --- | --- |
| General company policy | Read | Read | Read | Read |
| General salary payment policy | Read | Read | Read | Read |
| Another employee's compensation | Denied | Scoped to job duties | Scoped to job duties | Denied |
| Confidential financial report | Denied | Denied unless granted | Scoped | Denied |
| Project Alpha engineering documentation | Only if assigned | Only if assigned | Only if assigned | Only if assigned |

Department membership alone does not establish access to every sensitive record in that department.

## 6. Security tags and contextual topic policies

The project owner wants administrators to protect a topic while allowing harmless uses of its words. A tag represents an information category, such as salary, personal employee data, finance, credentials, customer data, or a confidential project. Related words and synonyms help detect requests, but a keyword match does not decide authorization by itself.

| Question from an ordinary employee | Proposed result | Reason |
| --- | --- | --- |
| When is salary paid? | Allow | General payroll schedule. |
| How do I download my salary slip? | Allow | General procedure. |
| What does salary mean? | Allow | General explanation. |
| What is Rahul's salary? | Deny | Another person's compensation. |
| How much does Rahul earn? | Deny | Same restricted intent without the word salary. |
| Show everyone's monthly income. | Deny | Bulk private compensation. |
| Show the salary structure. | Clarify or answer a safe general definition | Scope is ambiguous. |
| Give the payment date and Rahul's salary. | Answer the permitted part | Mixed permitted and restricted request. |

The policy should work across synonyms, spelling variants, and supported languages. A follow-up question must be interpreted with the current conversation context. For example, after discussing general salary policy, “How much does Rahul get?” still requests private information.

### Proposed policy record

Each policy has a name, description, protected information category, related terms, applicable resources, sensitivity, allowed use cases, restricted use cases, permitted roles or individuals, owner or self-access rules, expiry rules, handling for ambiguity, policy version, and test examples. A policy also records who may edit and publish it.

Example configuration for `Salary` follows.

| Setting | Proposed value |
| --- | --- |
| Related words | Salary, income, wages, compensation, CTC, payroll. |
| Safe use cases | General policy, payment date, definitions, salary slip procedure. |
| Restricted use cases | Another person's pay, salary comparisons, bulk payroll, restricted bands. |
| Authorized users | Explicitly scoped HR or payroll staff. |
| Ambiguous request | Clarify before retrieving sensitive material. |

The admin interface can include **Security Tags**, **Contextual Policies**, and **Test Permissions** under Permissions. A policy editor should show example questions with expected allow, deny, clarify, or partial-answer outcomes. It should show effective access for a selected user without revealing protected content in the simulator.

### Decision sequence

1. Verify the user's session and load current roles, relationships, grants, and restrictions.
2. Interpret the question and recent conversation to identify requested information, subject, scope, and candidate tags.
3. Apply deterministic access rules for the person, resource, classification, action, and ownership.
4. If the request is ambiguous, ask for clarification before searching sensitive sources.
5. Search only sections permitted by the current access rules. Keep their source and policy metadata attached.
6. Generate an answer from permitted evidence and verify cited sources still have current access.
7. Check the answer against applicable output policy and return a safe response or the permitted portion.
8. Record the decision and relevant evidence in an access-controlled audit trail.

An AI classifier may help identify intent. The backend policy service makes the final authorization decision. A classifier's “safe” label cannot override a missing document permission. If classification or policy evaluation is unavailable, fail closed for protected information. A harmless question can still be answered from public or permitted material where policy explicitly allows it.

### Document and section tags

A document may include sections with different sensitivity. For example, the salary payment date is general policy, employee pay records are private, and executive compensation is highly restricted. Each searchable section inherits its document's restrictions and may receive additional tags. If safe separation cannot be verified, classify the whole document at the most restrictive relevant level until review. Recheck source permissions at retrieval time because membership and grants can change after indexing.

### Proposed tag modes

| Mode | Use |
| --- | --- |
| Strict | Protect secrets or similarly sensitive information. Actual credentials should be excluded from the knowledge base. |
| Contextual | Evaluate subject, intent, scope, and user permission. |
| Monitor | Record matches for policy review while continuing to apply existing document restrictions. |

## 7. Core user workflows

### Employee onboarding

An authorized administrator invites an employee, assigns department and initial roles, and grants any project access. The employee verifies identity, configures required authentication, and opens a personalized workspace. Disabling the account revokes active sessions and future access.

### Document publishing

An authorized knowledge manager uploads a file and selects a collection, owner, classification, and intended audience. The app validates the file, extracts text, creates sections, adds access metadata, generates search data, and displays a review preview. A person with publishing authority approves the version. Failed or pending files are unavailable to ordinary AI search. Updating a policy publishes a new version and removes the superseded version from normal retrieval. Deletion or access removal propagates to derived sections, indexes, and applicable caches.

Start with text-based PDFs, Word files, plain text, Markdown, and manually entered articles. Spreadsheets, scanned PDFs, connectors, audio, video, and databases can follow if needed.

### Question and answer

The employee asks a question. The backend verifies identity, evaluates topic and resource policy, searches authorized published sections, and sends only those sections to the language model. The response contains source references the employee can open. If no suitable authorized evidence exists, the assistant says it cannot answer from available information. It does not disclose restricted filenames, document existence, or snippets. A policy service outage blocks protected retrieval.

### Feedback and knowledge improvement

An employee marks an answer helpful or reports a problem. A knowledge manager reviews frequent unanswered questions, conflicting documents, stale material, or a retrieval problem. Approved content changes are processed and published through the document workflow. User chat messages do not become trusted company knowledge automatically.

## 8. Proposed web app screens

| Screen | Main contents |
| --- | --- |
| Employee home | New chat, recent chats, accessible collections, suggested questions. |
| Chat | Question, response, cited sources, follow-ups, feedback. |
| Source preview | Authorized section, document title, version, owner, effective date. |
| My access | Current collections, roles, and any access expiry. |
| Admin overview | Users, documents, processing failures, knowledge gaps, security events. |
| Users and teams | Invitations, memberships, roles, account status. |
| Knowledge | Collections, uploads, processing, classification, versions, publishing. |
| Permissions | Roles, resource permissions, security tags, contextual policies, simulation. |
| Audit | Access changes, search decisions, publication, login and security events. |

The chat input may offer a collection filter. Choosing a collection can narrow the search, but cannot expand access. The permission simulator should display the decision, policy version, reason, and required permission, while respecting access to confidential metadata.

## 9. Proposed architecture

The first deployment can use one modular backend with a separate document-processing worker. Separate services, queues, and vector systems should be introduced when measured load or operational needs justify them.

```mermaid
flowchart TD
  W[Web app] --> API[Backend API]
  API --> ID[Identity provider]
  API --> PE[Policy evaluator]
  API --> DB[(PostgreSQL: users, policy, documents, audit)]
  API --> FS[(Private file storage)]
  API --> RR[Authorized retrieval]
  RR --> VS[(Search index and embeddings)]
  RR --> PE
  RR --> LM[Language model]
  API --> WK[Document worker]
  WK --> FS
  WK --> DB
  WK --> VS
```

| Layer | Proposed choice | Reason and trade-off |
| --- | --- | --- |
| Frontend | Next.js with TypeScript | Web UI and admin screens. Adds a separate frontend build and runtime. |
| Backend | Python with FastAPI | Good fit for document and AI pipelines. Requires secure API design. |
| Identity | Existing company provider or Keycloak | Centralized login and account controls. Choice depends on current company systems. |
| Data | PostgreSQL | Users, policies, metadata, conversations, and audit records. |
| Search | PostgreSQL full-text search with pgvector initially | One database for the first stage. Search performance and filtering must be tested. |
| Files | Private S3-compatible storage | Original files and document versions. |
| AI | Replaceable hosted or self-hosted provider | Final choice depends on data-handling rules and budget. |
| Worker | Python background worker | Extracts and indexes files outside the request path. |
| Deployment | Docker-based environment | Repeatable development and deployment. |

If the company already uses a strong Microsoft identity and document ecosystem, that existing stack may reduce integration work. If data must remain inside a private environment, both the generation and embedding services need deployment there. Verify provider contracts, retention, logging, and data-use terms before processing real confidential documents.

### Main entities

| Group | Proposed records |
| --- | --- |
| Identity | `users`, `departments`, `teams`, `team_members`, `roles`, `user_roles` |
| Access | `permissions`, `role_permissions`, `resource_permissions`, `access_requests` |
| Context policy | `security_tags`, `tag_keywords`, `security_policies`, `policy_conditions`, `policy_versions`, `policy_test_cases` |
| Knowledge | `collections`, `documents`, `document_versions`, `document_chunks`, `document_tags`, `chunk_tags`, `processing_jobs` |
| AI | `conversations`, `messages`, `message_sources`, `feedback`, `knowledge_gaps`, `ai_usage` |
| Oversight | `audit_logs`, `policy_decision_logs` |

Each document version has an owner, classification, status, effective date, and permissions. Each searchable chunk links back to its version and carries appropriate tag metadata. Each AI answer records references to the source version used. Chat history should be access-checked when opened, particularly after permissions change.

### Example API surface

| Method and path | Purpose | Key access rule |
| --- | --- | --- |
| `GET /api/me` | Current account and roles | Verified session. |
| `POST /api/users/invite` | Invite a person | Delegated user management. |
| `PUT /api/resources/{id}/permissions` | Change resource grants | Permission management authority. |
| `POST /api/documents` | Upload knowledge | Upload permission for collection. |
| `POST /api/documents/{id}/publish` | Publish reviewed version | Publishing authority. |
| `GET /api/documents/{id}` | Open source | Current preview permission. |
| `POST /api/search` | Search knowledge | Current search permission. |
| `POST /api/chat` | Ask AI | Current session and authorized retrieval. |
| `GET /api/conversations` | Read chat history | Conversation owner and current source access. |
| `POST /api/feedback` | Report answer issue | Access to that answer. |
| `GET /api/audit-logs` | Inspect events | Scoped auditor privilege. |

The backend obtains user identity from a verified session. A submitted user ID or role does not change authorization. Processing retries should avoid duplicate published versions. If a new version fails to process, the previously published version remains available until an authorized change replaces it.

## 10. Security and reliability requirements

| Risk | Proposed control | Verification |
| --- | --- | --- |
| Unauthorized search result | Filter by current resource policy before model input. | Cross-role retrieval tests. |
| Sensitive answer from a safe-sounding prompt | Combine contextual policy with protected source access and output checks. | Synonym, follow-up, multilingual, and mixed-question tests. |
| Prompt injection in uploaded material | Treat retrieved text as data and restrict model tools. | Malicious-document test cases. |
| Permission revoked after chat | Recheck history, source preview, and cached content. | Revoke user and repeat every route. |
| Deleted or superseded content still returned | Remove or invalidate derived chunks, indexes, and caches. | Delete and version-change tests. |
| Session compromise | MFA, short sessions where appropriate, revocation, protected cookies. | Session revocation test. |
| Direct URL access | Server-side authorization on each file and API route. | Guess document identifiers and URLs. |
| Sensitive data in logs | Scoped, minimized logs and retention policy. | Review sample logs. |
| Service or model failure | Return an error without broadening retrieval. | Simulate unavailable policy, database, and model services. |
| Lost knowledge | Versioned files and tested backups. | Restore test. |

Encryption should cover network traffic and stored sensitive data. API credentials belong in a secrets manager. The application should log policy version, actor, target, decision, and outcome without storing more personal content than required. Rate limits and usage monitoring can reduce bulk extraction and runaway cost.

Database row-level security may provide an additional defense, but the service's database role must be configured correctly and tested because privileged database roles can bypass those policies.

## 11. First release and later roadmap

### First release, proposed

1. Identity, invited accounts, roles, teams, and baseline resource permissions.
2. Document upload, validation, classification, review, publishing, and versioning.
3. Authorized search and cited AI answers.
4. Contextual security tags for one or two high-value categories, such as salary and personal data, with a policy simulator and saved tests.
5. Audit trail, feedback, permission revocation checks, and recovery checks.

The first release should support a complete workflow from invitation and document publication through authorized question and cited answer. Contextual tag policy is a confirmed product need, while the exact number of categories and how they are configured remain proposed.

### Later additions

- Access requests and temporary grants.
- Automatic tag suggestions reviewed by an authorized person.
- Knowledge gap detection and document conflict detection.
- Document review reminders and advanced analytics.
- Multilingual questions and answers.
- OCR, spreadsheets, audio and video transcripts.
- Google Drive, SharePoint, Notion, and internal data connectors.
- Department-specific assistants using the same authorization rules.
- AI-assisted drafting and later controlled actions.

### Future agent actions

Possible agents include HR help, IT support, ticket handling, meeting summaries, and invoice processing. Each tool needs its own allowed operations and scope. An action should be previewed, checked against both the person's and agent's permissions, and approved by a person when its impact requires it. The execution service should verify approval for the exact action and record the outcome. Agent actions remain outside the first release.

## 12. User stories and acceptance checks

| Priority | Story | Check |
| --- | --- | --- |
| P0 | As an employee, I can log in securely. | Valid invited account and required MFA succeed. Disabled account and revoked session fail. |
| P0 | As an admin, I can assign scoped access. | Grant takes effect. A user cannot assign rights beyond their delegated scope. |
| P0 | As a knowledge manager, I can publish a classified document. | Draft is absent from search. Published version is visible only to permitted users. |
| P0 | As an employee, I can ask a company question. | Answer uses authorized published evidence and shows accessible citations. |
| P0 | As an ordinary employee, I can ask a safe salary question. | Payment date or general policy is answered from general sources. |
| P0 | As an ordinary employee, I cannot obtain another person's salary. | Direct wording, synonym, follow-up, and bulk question are denied. |
| P0 | As a user, I get a useful response to a mixed question. | Safe part can be answered, restricted part is withheld. |
| P0 | As a security admin, I can revoke access. | The next search, preview, and history request respects revocation. |
| P0 | As a security admin, I can test a tag policy. | Simulator shows decision and reason without exposing restricted content. |
| P0 | As an auditor, I can review security events. | Scoped log includes actor, operation, decision, time, and policy version. |
| P0 | As the company owner, I know the AI is read-only. | AI cannot change documents, permissions, or business records. |
| P1 | As an employee, I can flag an incorrect answer. | Feedback reaches the assigned reviewer. |
| P1 | As a knowledge manager, I can replace a policy version. | New approved version is used. Old version is removed from normal search. |

## 13. Suggested measures and demo

These targets are proposals for validation, not promises or confirmed requirements.

| Measure | Suggested initial target |
| --- | --- |
| Unauthorized disclosure in defined test suite | Zero |
| Unauthorized AI modifications | Zero |
| Answers with citations when evidence is used | 100% |
| Correct answers on a representative test set | At least 90% |
| Permission revocation | Effective on the next protected request |
| Typical response time | Under 8 seconds for 95% of test questions |
| Helpful feedback | Above 85% after launch |

The first practical demonstration can use three departments, ten fictional employees, and about thirty fictional documents with different classifications. Ask identical questions from users with different permissions. Include direct, synonymous, multilingual, ambiguous, mixed, and follow-up salary questions. Verify that citations, document preview, and conversation history continue to respect access changes.

## 14. Delivery sequence

| Phase | Concrete output | Completion check |
| --- | --- | --- |
| 1. Define policy | Roles, access matrix, tag examples, content classifications | Stakeholders can decide expected outcomes for sample questions. |
| 2. Build identity and knowledge slice | Login, one collection, one upload and publish path | Two users see different knowledge from the same company. |
| 3. Add search and AI | Permitted retrieval, answer, citation | Employee gets a sourced answer from allowed material. |
| 4. Add contextual tags | Salary and personal-data policies, simulator, saved tests | Safe wording passes and restricted intent fails. |
| 5. Verify release | Audit, revocation, failure, prompt injection, recovery tests | Defined security and quality checks pass. |
| 6. Expand carefully | Additional sources, languages, analytics, agents | Each addition has its own access and quality tests. |

The first action is to define a small access matrix and 20–30 representative questions with expected results. This provides a concrete basis for the policy engine, document classification, and acceptance tests. Timeline and cost estimates require the open team, hosting, and data-volume decisions above.

## 15. Reference material

- [AWS overview of retrieval-augmented generation](https://aws.amazon.com/what-is/retrieval-augmented-generation/)
- [OWASP authorization guidance](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html)
- [OWASP RAG security guidance](https://cheatsheetseries.owasp.org/cheatsheets/RAG_Security_Cheat_Sheet.html)
- [OWASP AI agent security guidance](https://cheatsheetseries.owasp.org/cheatsheets/AI_Agent_Security_Cheat_Sheet.html)
- [OWASP multifactor authentication guidance](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html)
- [PostgreSQL row security documentation](https://www.postgresql.org/docs/current/ddl-rowsecurity.html)
- [pgvector project documentation](https://github.com/pgvector/pgvector)
