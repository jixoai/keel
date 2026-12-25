# error-surface Specification

## Purpose
TBD - created by archiving change keel-native-header-auth. Update Purpose after archive.

## Requirements

### Requirement: A danger toast can be copied

A `danger` toast with a title or description MUST offer a copy action. Pressing
it copies the visible title and description (newline separated) through the
platform clipboard and reports `已复制错误` only after the write resolves.

#### Scenario: native window error
- **WHEN** the client shows a danger toast such as `新建会话失败`
- **THEN** a `复制错误` action is visible next to dismiss
- **AND** pressing it copies the title and reason without closing the toast.

#### Scenario: clipboard unavailable
- **WHEN** the platform refuses the clipboard write
- **THEN** the toast remains readable and the action stays available; no
  success label is claimed.
