## English

Each naru v0.5.0 archive now includes `GO-COMPONENTS.json`. It lists the executable SHA-256, platform, Go version, selected build settings and Go modules. Packaging regenerates this file from the binary and checks all seven archive members before signing.

- **Upgrading from v0.4.1** requires no configuration or receipt changes. Add `GO-COMPONENTS.json` to any archive allowlist. The five platform downloads and `SHA256SUMS` keep their naming scheme.
- [Verify both the archive and manifest](https://github.com/Chaebin-Park/naru/blob/v0.5.0/docs/release-trust.md) before extraction. Then compare the executable hash with `binary.sha256`. The inventory alone cannot establish provenance, full dependency coverage or vulnerability status.

## 한국어

naru v0.5.0부터 각 배포 압축 파일에 `GO-COMPONENTS.json`을 포함합니다. 실행 파일의 SHA-256, 플랫폼, Go 버전, 주요 빌드 설정과 Go 모듈을 확인할 수 있습니다. 서명 전에 실행 파일에서 목록을 다시 생성하고 압축 파일 안의 7개 항목을 모두 대조합니다.

- **v0.4.1에서 업그레이드할 때** 설정과 실행 기록을 변환할 필요가 없습니다. 압축 파일 내부의 허용 목록을 사용한다면 `GO-COMPONENTS.json`을 추가하세요. 플랫폼별 배포 파일 5개와 `SHA256SUMS`의 이름 규칙은 유지됩니다.
- 압축을 풀기 전에 [배포 파일과 체크섬 목록의 출처를 검증](https://github.com/Chaebin-Park/naru/blob/v0.5.0/docs/release-trust.md)하세요. 이후 실행 파일의 해시를 `binary.sha256`과 비교하세요. 목록만으로는 출처나 전체 의존성, 취약점 유무를 보증할 수 없습니다.
