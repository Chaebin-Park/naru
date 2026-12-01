# naru

[English](README.md)

naru는 저장소 검사를 실행하고 각 결과가 어떤 입력에 적용되는지 기록합니다. 작업 완료나 Git 푸시 전에는 현재 파일에 유효한 통과 기록이 있는지 확인할 수 있습니다.

## 설치와 시작

Go 1.23 이상에서 [최신 공개 버전](https://github.com/Chaebin-Park/naru/releases/latest)을 설치합니다. 설치 이후 명령은 프로젝트 디렉터리에서 실행합니다.

```sh
go install github.com/Chaebin-Park/naru/cmd/naru@latest
naru init
naru check
naru status
```

초기화한 뒤 `.naru/config.yaml`을 검토하세요. 검사 명령이 사용하는 파일이 변경되면 이전 기록을 무효화할 수 있도록 명령과 입력 패턴을 지정합니다. 필요한 빌드 설정과 의존성 목록도 입력에 포함하세요. 모드는 필수 검사 집합을 선택합니다. 현재 작업 사본의 모드를 바꾸려면 `naru mode <name>`을 실행합니다.

개발 버전에서는 `naru inputs test`로 해당 검사를 실행하지 않고 선택된 파일을 미리 볼 수 있습니다. `naru inputs --json test`는 정렬된 전체 상대 경로 목록을 반환하며, 텍스트는 분류별 최대 20개만 표시합니다. 입력이 없으면 종료 코드 1을 반환합니다. Git에서 무시하는 파일과 탐색에서 제외된 실행 상태는 목록에 포함되지 않습니다. 이 명령은 파일 목록을 미리 보여주며 검사 결과 판정이나 의존성 자동 탐색을 수행하지 않습니다.

개발 버전의 `naru doctor --json`은 현재 모드의 로컬 실행 준비 상태를 점검합니다. `--mode code`로 모드를 지정할 수도 있습니다. 선언된 도구·운영체제, 셸, 작업 폴더, 입력 수를 확인하며 검사·버전 조회 명령이나 복구는 실행하지 않습니다. `ready: true`는 이 사전 조건이 갖춰졌다는 뜻이며 검사 통과나 에이전트 훅 로드를 뜻하지 않습니다. 선택적인 훅 파일은 JSON 문법만 확인합니다. 종료 코드는 준비 완료 0, 사전 조건 부족 1, 사용법·설정·모드 오류 64, 조회·출력 실패 70입니다.

## 결과 확인과 적용

| 결과 | 조치 |
| --- | --- |
| 통과 | 검사 기록이 현재 선언된 입력과 검사 정의에 일치합니다. |
| 누락 또는 오래된 기록 | 필수 검사를 다시 실행합니다. |
| 실패 | 검사 출력을 확인해 원인을 수정한 뒤 다시 실행합니다. |
| 무효 또는 중단 | 실행 기록을 확인하고 복구 절차를 따릅니다. |

자동화에는 `naru status --json`, 보고서에는 `naru status --markdown`을 사용합니다. 두 옵션은 동시에 사용할 수 없습니다. NOT VERIFIED와 같이 충족되지 않은 조건도 게이트가 차단합니다. 게이트는 기존 기록을 평가합니다. 새 기록을 만들려면 `naru check`를 실행합니다.

[Claude Code 및 Codex 예제](examples/agent-hooks/README.md)를 참고해 에이전트에 훅을 설정합니다. 검사 기록이 없을 때와 검사에 통과했을 때 각각 훅이 실제로 동작하는지 확인하세요. Git 훅에는 `naru gate pre-push`를 사용할 수 있습니다. CI는 자체 체크아웃에서 검사를 실행해야 합니다.

## 프로젝트 검사와 복구

- Android, Spring Boot, Web 프로젝트는 저장소 내 팩을 예제로 사용할 수 있습니다. 각 팩에 필요한 도구와 입력·내보내기 범위를 확인하세요. [팩](docs/packs.md)
- 기준본을 승인하기 전에 후보의 계약 변경 사항을 확인하세요. 사람이 전달한 검사에는 별도의 근거 출처와 유효 조건이 적용됩니다. [기준본](docs/baselines.md) · [검사 결과 전달](docs/relay.md)
- 로컬 검사 로그와 기록은 버전 관리에서 제외하세요. 검사가 중단되면 상태를 지우기 전에 복구 절차를 따릅니다. Windows에서는 취소 후에도 하위 프로세스가 남을 수 있습니다. [실행 기록과 복구](docs/execution-records.md)

## 다운로드와 지원 범위

릴리즈 페이지에서 운영체제와 아키텍처에 맞는 압축 파일을 내려받습니다. 압축을 풀기 전에 SHA-256 해시를 해당 릴리즈의 `SHA256SUMS`와 비교하세요. 빌드 증명이 있는 릴리즈는 신뢰 정책에 따라 워크플로, 태그, 소스 커밋을 검증합니다. [릴리즈](https://github.com/Chaebin-Park/naru/releases) · [릴리즈 신뢰 정책](docs/release-trust.md)

다음은 v0.3.0을 기준으로 2026-12-01에 확인한 검증 범위입니다. 모든 검사 명령에는 POSIX `sh`와 해당 프로젝트의 도구가 필요합니다.

| 플랫폼 | 검증한 범위 | 남은 제한 |
| --- | --- | --- |
| macOS arm64 | 네이티브 전체 테스트, 임시 설치, 검사·취소·복구 테스트 | 한 호스트와 로컬 파일시스템에 한정됩니다. [근거](docs/reliability-performance.md) |
| Linux amd64 / Ubuntu 24.04 | Go 1.23.12와 1.27.4에서 실행·복구를 포함한 전체 race 테스트 | 기록된 CI 환경에 한정됩니다. [근거](docs/linux-verification.md) |
| Windows amd64 / Git Bash | 공백·한글 경로, 검사, 취소·시간 초과, 상태 확인 후 복구, 로컬 pre-push | 취소 후 하위 프로세스가 남을 수 있습니다. 전체 테스트와 키보드 Ctrl-C는 미검증입니다. [근거](docs/windows-verification.md) |
| Linux arm64 / Rocky Linux 9.8, XFS | 네이티브 status 측정 | 설치·검사·취소·복구의 전체 수명주기는 미검증입니다. [근거](docs/linux-status-measurement.md) |
| macOS amd64 | 교차 빌드한 배포 파일 | 실제 실행은 미검증입니다. |

파일시스템 검증은 기록된 호스트와 테스트 환경에 한정됩니다. Linux ARM64 실험에는 XFS가 기록되어 있습니다. 다른 파일시스템 종류는 별도로 검증하지 않았으며 네트워크 파일시스템도 미검증입니다. 모든 플랫폼에서 취소 후 상태와 프로세스를 확인하는 수동 복구가 필요할 수 있습니다. [복구 절차](docs/execution-records.md#interrupted-owners-and-manual-recovery)

실제 훅 검증은 기록된 macOS 환경의 Claude Code 2.1.318과 Codex CLI 0.166.0을 대상으로 오래된 기록 차단·재검사와 NOT VERIFIED 경로를 확인했습니다. 다른 버전과 에이전트 호스트는 별도의 실제 세션 검증이 필요합니다. [에이전트 검증](docs/verification.md)

성능 수치는 기록된 워크로드에 한정됩니다. 소스 `c15a6d6`의 동일 조건 Linux warm 비교에서 일반 status p95는 0.792초, 감시를 포함한 계측은 3.409초였습니다(파일 10,000개, 100 MiB, 검사 3개, 각각 30회). 일반 status는 해당 워크로드에서 제안된 2초 목표를 충족했으며, 보호 계측 시간에는 감시 비용이 포함됩니다. [측정 결과](docs/linux-status-measurement.md)

## 기여

[기여 안내](CONTRIBUTING.md)와 [변경 이력](CHANGELOG.md)을 참고하세요. [MIT 라이선스](LICENSE)로 배포합니다.
