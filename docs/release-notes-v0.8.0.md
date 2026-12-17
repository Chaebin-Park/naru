## English

naru v0.8.0 includes a [GitHub team CI example](https://github.com/Chaebin-Park/naru/blob/v0.8.0/docs/team-ci.md) for Go projects. A trusted workflow checks the PR revisions, workflow definition and exact run attempt before publishing `naru/team-ci`. Re-run all jobs after a failure.

The example lives in the source tree. Existing CLI configuration and receipts need no migration. To block merges, configure a required status separately. We tested GitHub status reporting and enforcement on a disposable Git mirror. GitHub-hosted branch protection was unavailable in the private test repository.

## 한국어

naru v0.8.0에 Go 프로젝트용 [GitHub 팀 CI 예제](https://github.com/Chaebin-Park/naru/blob/v0.8.0/docs/team-ci.ko.md)를 추가했습니다. 기본 브랜치의 판정 작업이 PR 커밋, 검사 정의와 실행 회차를 확인한 뒤 `naru/team-ci` 상태를 기록합니다. 실패 후에는 전체 작업을 다시 실행하세요.

예제는 소스 저장소에 있습니다. 기존 CLI 설정과 검사 기록은 그대로 사용할 수 있습니다. 병합을 차단하려면 필수 상태를 별도로 지정하세요. GitHub의 상태 기록과 별도 Git 미러의 반영 차단을 확인했습니다. 비공개 시험 저장소에서는 GitHub 자체 브랜치 보호를 사용할 수 없었습니다.
