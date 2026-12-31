# SatronixOS

**Debian 13 기반 서버 운영체제**

![Version](https://img.shields.io/badge/version-0.1_dev-blue)
![Base](https://img.shields.io/badge/base-Debian_13-a81d33)
![Arch](https://img.shields.io/badge/arch-amd64_%7C_arm64_(UEFI)-4b5563)
![License](https://img.shields.io/badge/license-Apache_2.0-green)

SatronixOS는 Debian 13(`trixie`)을 기반으로 저장소, 파일 공유, 네트워크, 보안, 백업 및 컨테이너 환경을 웹 관리 콘솔로 통합한 서버 운영체제입니다.  
권한이 분리된 구조와 명시적인 설정 관리를 통해 안정적이고 예측 가능한 서버 운영 환경을 제공합니다.

## 핵심 특징

- **통합 웹 관리 콘솔**  
  시스템 상태 모니터링, 저장소 구성, 파일 공유, 사용자·그룹, 네트워크, 방화벽, 인증서, 패키지, 로그를 단일 웹 인터페이스에서 제어합니다.
- **권한 분리 및 설정 보호**  
  웹 인터페이스와 시스템 제어 영역을 분리해 최소 권한으로 동작하며, 외부에서 직접 수정한 설정 파일은 임의로 덮어쓰지 않고 감지해 알립니다.
- **Btrfs · RAID 기반 저장소**  
  단일 디스크 Btrfs와 `mdadm` RAID 1·5·6, SMART 상태 진단, 무결성 검사(Scrub), 외장 암호화 백업(Restic)을 지원합니다.
- **표준 Linux 호환성**  
  Debian 13 패키지와 Docker 컨테이너 생태계를 그대로 따르며, `amd64`와 `arm64` UEFI 64비트 환경을 지원합니다.

## 구성 영역

| 영역 | 주요 구성 |
| --- | --- |
| **시스템** | 대시보드, 시스템 정보, 프로세스·로그 센터, 전원·서비스 제어, 설정 백업·초기화 |
| **저장소** | 디스크, 볼륨(Btrfs), RAID 1·5·6, SMART, 외장 장치 |
| **파일 공유** | 공유 폴더, SMB, SFTP, 웹 파일 관리자, 사용자·그룹 |
| **네트워크 · 보안** | DHCP/고정 IP, mDNS(`satronix.local`), SSH, 방화벽(`nftables`), HTTPS · Let's Encrypt, 보안 감사(Lynis · debsecan) |
| **패키지 · 백업** | APT 패키지 관리, Docker 컨테이너, 자동 보안 업데이트, 외장 암호화 백업(Restic) |

## 다운로드 (`0.1 dev`)

| 아키텍처 | 설치 이미지 (ISO) |
| --- | --- |
| **x86_64 (`amd64` UEFI)** | [satronix-os-0.1.0-dev-amd64.iso](https://github.com/leesangmin0802/satronix-os/releases/download/v0.1.0-dev/satronix-os-0.1.0-dev-amd64.iso) |
| **ARM64 (`arm64` UEFI)** | [satronix-os-0.1.0-dev-arm64.iso](https://github.com/leesangmin0802/satronix-os/releases/download/v0.1.0-dev/satronix-os-0.1.0-dev-arm64.iso) |

- Debian 13 패키지(`.deb`), SHA-256 체크섬 및 설치 안내는 [0.1 dev 문서](docs/releases/v0.1-dev.md)에서 확인할 수 있습니다.
- 전체 릴리스 파일: [GitHub Releases](https://github.com/leesangmin0802/satronix-os/releases)

## 버전 문서

- [버전별 안내](docs/releases/README.md)
- [0.1 dev](docs/releases/v0.1-dev.md)
- [0.2 dev](docs/releases/v0.2-dev.md)

## 라이선스

SatronixOS는 [Apache License 2.0](LICENSE)으로 배포됩니다. 서드파티 의존성 고지는 [백엔드](deploy/licenses/backend-dependencies.txt) 및 [웹 UI](web/public/licenses/dependencies.txt)에서 확인할 수 있습니다.

개발 및 소스 빌드 문서는 [docs/development.md](docs/development.md)를 참고하세요.

## 미리보기

![SatronixOS GRUB 부팅 화면](docs/assets/grub-sample.jpg)
