## English

Use `naru hooks install` at the Git project root to install the pre-push hook. Repeating it keeps a current script intact. `naru hooks update` migrates an existing original script, and `naru hooks uninstall` removes a recognized script. Both refuse edited hooks and custom hook managers. Linked worktrees share the hook. Avoid concurrent edits. Only `install --force` replaces an unrelated regular hook without a backup.

Use `naru doctor --share` alone for a JSON summary of readiness, exit code and counts of checks, issues and warnings. It omits project text, paths, commands and error details. Review the counts before sharing. Detailed `doctor --json` output and check logs can still contain sensitive data.

No configuration or receipt migration is required from v0.6.0. Git hook management is separate from Claude Code and Codex settings.

## 한국어

Git 프로젝트 루트에서 `naru hooks install`로 pre-push 훅을 설치합니다. 같은 명령을 반복해도 최신 스크립트는 그대로 유지됩니다. `naru hooks update`는 기존 원본을 갱신하고 `naru hooks uninstall`은 확인된 원본만 제거합니다. 수정한 훅이나 별도 훅 관리자를 사용하면 두 명령 모두 중단됩니다. 연결된 워크트리는 훅을 공유하므로 동시에 편집하지 마세요. `install --force`는 다른 일반 훅 파일도 백업 없이 교체합니다.

`naru doctor --share`를 단독으로 실행하면 준비 상태와 종료 코드, 검사·문제·경고 건수만 JSON으로 출력합니다. 프로젝트 이름, 경로, 명령, 오류 상세는 포함하지 않습니다. 공유 전 건수를 검토하세요. 상세 출력인 `doctor --json`과 검사 로그에는 민감정보가 포함될 수 있습니다.

v0.6.0에서 설정이나 검사 기록을 변환할 필요가 없습니다. Git 훅 관리 명령은 Claude Code와 Codex 설정을 변경하지 않습니다.
