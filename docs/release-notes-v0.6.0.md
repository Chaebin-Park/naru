## English

naru v0.6.0 adds an [offline verification kit](https://github.com/Chaebin-Park/naru/blob/v0.6.0/docs/offline-release.md) for production releases. Prepare the kit online with GitHub CLI 2.96.0 and a separately reviewed checkout. Transfer the root fingerprint, approved tag and commit through an independent authenticated channel.

Offline verification checks the provenance of all six files and the five archive hashes before copying verified bytes to a new folder. It does not disconnect the host or detect subsequent revocations.

Upgrading from v0.5.0 requires no configuration, receipt or archive layout changes. The tool lives in the source checkout. The five platform archives and SHA256SUMS remain the only release assets.

## 한국어

naru v0.6.0에 [오프라인 검증 키트](https://github.com/Chaebin-Park/naru/blob/v0.6.0/docs/offline-release.ko.md)를 추가했습니다. 별도로 검토한 저장소와 GitHub CLI 2.96.0으로 온라인에서 준비한 뒤, 신뢰 자료 해시와 승인된 태그·커밋을 독립된 인증 경로로 전달하세요.

오프라인에서 배포 파일 6개의 출처와 압축 파일 5개의 해시를 확인한 뒤 검증된 파일만 새 폴더에 복사합니다. 네트워크는 별도로 차단해야 하며 자료를 받은 뒤 발생한 신뢰 철회는 감지할 수 없습니다.

v0.5.0의 설정·실행 기록·압축 파일 구조를 그대로 사용합니다. 도구는 소스 저장소에 있으며 공개 배포 파일은 플랫폼별 압축 파일 5개와 SHA256SUMS로 유지됩니다.
