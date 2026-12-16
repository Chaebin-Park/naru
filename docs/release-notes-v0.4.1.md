## English

**naru v0.4.1** explains why Unix process cleanup could not be confirmed. The diagnostic distinguishes a process group still present after 100 ms, a denied or failed probe, and an output drain timeout. The two intermittent extraction failures remain under investigation.

No configuration or receipt migration is required from v0.4.0. If you see `owner_lost`, confirm that the process tree has stopped and preserve the record before following the [manual recovery procedure](https://github.com/Chaebin-Park/naru/blob/v0.4.1/docs/execution-records.md#interrupted-owners-and-manual-recovery). Windows tests cover isolated console events, timeouts and retry behavior. Physical keyboard delivery remains unverified.

Verify [the archive and SHA256SUMS](https://github.com/Chaebin-Park/naru/blob/v0.4.1/docs/release-trust.md) before extraction.

## 한국어

**naru v0.4.1**은 Unix에서 프로세스 정리를 확인하지 못한 이유를 표시합니다. 프로세스 그룹이 100ms 후에도 남은 경우, 조회 권한 거부 또는 기타 조회 오류, 출력 대기 시간 초과를 구분합니다. 간헐적으로 발생했던 추출 실패 두 건은 계속 추적합니다.

v0.4.0에서 설정이나 실행 기록을 변환할 필요는 없습니다. `owner_lost`가 표시되면 하위 프로세스까지 모두 종료됐는지 확인하고 원본 기록을 보존한 뒤 [수동 복구 절차](https://github.com/Chaebin-Park/naru/blob/v0.4.1/docs/execution-records.md#interrupted-owners-and-manual-recovery)를 따르세요. Windows 시험은 격리 콘솔 이벤트와 시간 초과, 재시도 동작을 다룹니다. 실제 키보드 입력은 아직 검증하지 않았습니다.

압축을 풀기 전에 [배포 파일과 SHA256SUMS를 검증](https://github.com/Chaebin-Park/naru/blob/v0.4.1/docs/release-trust.md)하세요.
