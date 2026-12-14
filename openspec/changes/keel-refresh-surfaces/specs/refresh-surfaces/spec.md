## ADDED Requirements

### Requirement: plugin inventory refresh affordance
The UI MUST omit obsolete page-level refresh buttons while retaining explicit error and empty-state recovery actions.

#### Scenario: plugin inventory
- GIVEN the plugin inventory is visible
- THEN no header refresh button is shown
- AND an error retry remains available

### Requirement: storage stream status copy
The storage mount status MUST describe live, reconnecting, unsupported, failed, or fallback refresh states rather than polling.

#### Scenario: storage stream status
- GIVEN storage stream state is known
- THEN the badge communicates the current stream state without using polling language

### Requirement: read wording
Manual snapshot recovery actions MUST use read-oriented wording in Chinese and English locale strings MUST remain key-set compatible.

#### Scenario: failed read
- GIVEN a read fails
- THEN the user sees read failure copy and can retry explicitly
