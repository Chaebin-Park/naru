## English

**After upgrading from v0.3.0, rerun your checks.** The effective timeout now contributes to the check definition, even when you use the default. Refresh surface and relay evidence through their usual workflows. Keep existing records intact.

- Run `naru doctor` to check prerequisites and `naru inputs <check>` to see which files a check selects.
- Use optional `bind` settings to invalidate results when declared public environment values, platform details, one-hop symlink targets or project tool files change. Tool files are checked for changes. The check does not prove which executable ran.
- Windows amd64 tracks checks and extractors from process creation. Incomplete execution blocks a pass. Inspect uncertain cleanup before retrying. Keyboard Ctrl-C remains unverified.

The five platform archives use Go 1.27.5. If you install from source, use a patched Go compiler. Verify the archive and SHA256SUMS before extraction. [Verification instructions](https://github.com/Chaebin-Park/naru/blob/v0.4.0/docs/release-trust.md)

## 한국어

**v0.3.0에서 업그레이드한 뒤 검사를 다시 실행하세요.** 기본값을 쓰더라도 실제 제한시간이 검사 정의에 포함됩니다. 외부 계약 검사와 전달받은 검사 결과도 기존 절차로 갱신하세요. 저장된 기록은 직접 수정하지 마세요.

- `naru doctor`로 실행 환경을 점검하고 `naru inputs <검사명>`으로 검사 대상 파일을 확인할 수 있습니다.
- `bind`를 설정하면 지정한 공개 환경 값, 플랫폼 정보, 한 단계 심볼릭 링크의 대상 파일이나 프로젝트 도구 파일이 바뀔 때 이전 결과가 무효화됩니다. 도구 파일의 변경을 감지하며 실제로 실행한 프로그램까지 확인하지는 않습니다.
- Windows amd64에서 검사와 추출기의 프로세스를 생성 시점부터 추적합니다. 실행이 끝나지 않으면 통과를 차단합니다. 정리 여부가 불확실하면 재시도 전에 상태를 확인하세요. 실제 키보드 Ctrl-C 동작은 아직 검증하지 않았습니다.

플랫폼별 배포 파일 5개는 Go 1.27.5로 빌드합니다. 직접 빌드할 때도 보안 패치를 적용한 Go를 사용하세요. 압축을 풀기 전에 배포 파일과 SHA256SUMS를 모두 검증하세요. [검증 안내](https://github.com/Chaebin-Park/naru/blob/v0.4.0/docs/release-trust.md)
