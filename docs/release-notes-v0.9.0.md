## English

The [Go team CI example](https://github.com/Chaebin-Park/naru/blob/v0.9.0/docs/team-ci.md) now requires an authorized review for changes to naru policy, the controller or the decision workflow. PR status shows who approved or how to retry.

Replace the trusted controller in your repository and mirror. Set `REVIEWERS` before deploying it. The default blocks policy changes. Re-run all worker jobs after an approval or dismissal. GitHub merge rules remain a separate setting. The example ships in the source tree. Existing CLI settings and receipts need no migration.

## 한국어

[Go 프로젝트용 팀 CI 예제](https://github.com/Chaebin-Park/naru/blob/v0.9.0/docs/team-ci.ko.md)에서 naru 정책, 판정 스크립트 또는 판정 워크플로를 변경할 때 지정 검토자의 승인을 확인합니다. PR 상태에 승인자 ID 또는 재검사 방법이 표시됩니다.

저장소와 미러의 판정 스크립트를 교체하기 전에 `REVIEWERS`를 설정하세요. 기본값은 정책 변경을 차단합니다. 승인하거나 철회한 뒤에는 검사 작업을 모두 다시 실행하세요. GitHub 병합 규칙은 별도로 설정해야 합니다. 예제는 소스 저장소에 있으며 기존 CLI 설정과 검사 기록은 그대로 사용할 수 있습니다.
