# SatronixOS

**Debian 13 (trixie) 기반 경량 오픈소스 서버 운영체제**

`amd64` · `arm64` (UEFI) | Apache License 2.0 | Version `0.2.0-dev`

SatronixOS는 Btrfs 저장소, RAID, 파일 공유 및 Docker 워크로드를 브라우저에서 통합 관리하는 경량 서버 운영체제입니다. 비특권 웹 API(`satronix-api`)와 권한이 제한된 루트 에이전트(`satronix-agent`)를 분리해 최소 권한 원칙으로 시스템을 제어합니다.

## 다운로드 및 설치

UEFI 64비트 시스템(`amd64` / `arm64`)용 최신 배포 ISO 이미지(`v0.1.0-dev`, 현재 `0.2.0-dev` 웹 UI 개편 진행 중)를 다운로드해 USB 드라이브에 기록한 뒤 부팅하면 대화형 설치기가 진행됩니다. 전체 배포 파일은 [GitHub Releases](https://github.com/leesangmin0802/satronix-os/releases)에서 확인할 수 있습니다.

| 아키텍처 | 설치 이미지 (ISO) | SHA-256 |
| --- | --- | --- |
| **x86_64 (`amd64` UEFI)** | [satronix-os-0.1.0-dev-amd64.iso](https://github.com/leesangmin0802/satronix-os/releases/download/v0.1.0-dev/satronix-os-0.1.0-dev-amd64.iso) | `49a5f69098e4f5ab5934faef00ad3eb2425211d178036890e3f3cdc1ba7f0f9c` |
| **ARM64 (`arm64` UEFI)** | [satronix-os-0.1.0-dev-arm64.iso](https://github.com/leesangmin0802/satronix-os/releases/download/v0.1.0-dev/satronix-os-0.1.0-dev-arm64.iso) | `9e669684e7bc0e88d8965c6ab3cb4794eed3ce352eb9983feb18108963328c24` |

- **Debian 13 패키지 (`.deb`)**: [amd64](https://github.com/leesangmin0802/satronix-os/releases/download/v0.1.0-dev/satronix-os_0.1.0-dev_amd64.deb) · [arm64](https://github.com/leesangmin0802/satronix-os/releases/download/v0.1.0-dev/satronix-os_0.1.0-dev_arm64.deb)
- **설치 순서**: ISO 부팅 → 설치 대상 디스크 선택 및 설치 → 재부팅 후 콘솔에 표시된 `http://<서버IP>:8080` 또는 `http://satronix.local:8080` 접속 → 초기 비밀번호 변경 및 마법사 완료

## 주요 기능

| 영역 | 구성 및 지원 기능 |
| --- | --- |
| **설치 · 초기 구성** | `amd64` / `arm64` UEFI 설치 ISO, 대화형 디스크 포맷 설치기, `.deb` · 멀티 아키텍처 APT 저장소, 초기 설정 마법사 |
| **저장소 · 디스크** | 단일 디스크 Btrfs 및 `mdadm` RAID 1·5·6 볼륨 구성, 고장 디스크 교체·재구축, 디스크 초기화(Wipe), Btrfs Scrub, SMART 진단 |
| **파일 공유 · 계정** | SMB · SFTP · 웹 파일 관리자(경로 이탈 차단), 공유 폴더 권한 및 휴지통, 사용자·그룹 정책 관리 |
| **네트워크 · 보안** | DHCP / 고정 IPv4(90초 자동 복구), Avahi mDNS(`satronix.local`), 트래픽 제어(QoS), `nftables` 방화벽, 내장 HTTPS · Let's Encrypt(HTTP-01) |
| **패키지 · 컨테이너** | Debian APT 패키지 관리(설치·업데이트·버전 변경·제거), Docker Engine / Compose 배포·컨테이너·이미지 관리 |
| **관제 · 백업** | 실시간 시스템 대시보드, 통합 로그 센터, Lynis · debsecan 보안 점검, 자동 보안 업데이트, Restic 외장 암호화 백업·복원, 설정 백업·초기화 |

## 보안 아키텍처

- **권한 분리**: 웹 서버(`satronix-api`)는 비특권 계정으로 동작하며, 특권 작업은 권한이 제한된 Unix 도메인 소켓을 통해 `satronix-agent`가 입력 검증 후 인자 배열(`exec.Command`)로만 실행합니다.
- **설정 보존**: 웹 UI 설정은 별도 drop-in 및 전용 경로(`/etc/satronix/*`, `/etc/netplan/60-satronix.yaml` 등)에 기록하며, 외부 수동 수정이 감지되면 덮어쓰기를 중단하고 변경 내역을 표시합니다.
- **초기 접근 보호**: 초기 웹 관리자(`admin` / `admin`)는 첫 로그인 시 비밀번호 변경을 강제하며, Argon2id 해시 저장 및 로그인 반복 실패 차단을 적용합니다. 해당 계정은 SSH·SMB 인증에 사용할 수 없습니다.

## 지원 사양 및 기본 접속

- **베이스 시스템**: Debian 13 (`trixie`)
- **지원 아키텍처**: `amd64`, `arm64` (UEFI 64비트 전용)
- **웹 관리 콘솔**: `http://<서버IP>:8080` 또는 `http://satronix.local:8080` (초기 상태 HTTPS 비활성, 설정에서 활성화 가능)

## 빌드 및 패키징

### 요구 사항

- **공통**: Go 1.26+, Node.js 22.12+, npm, GNU Make, Python 3
- **ISO 빌드 (Debian 13)**: `live-build`, `debootstrap`, `xorriso`, `squashfs-tools`, `dosfstools`, `mtools`, `grub-efi-<arch>-bin` (`arm64` 호스트에서 `amd64` ISO 교차 빌드 시 `qemu-user-static`, `binfmt-support` 추가 필요)

### 빌드 명령

```sh
# 바이너리·웹 UI 빌드 및 전체 테스트
make build
make test

# Debian 패키지(.deb) 및 멀티 아키텍처 APT 저장소 생성
make deb ARCH=amd64
make deb ARCH=arm64
make apt-repo

# UEFI 설치 ISO 생성 (Debian 13 환경)
sudo make iso ARCH=amd64
sudo make iso ARCH=arm64
```

산출물은 `build/` 디렉터리에 생성됩니다. 부트로더 및 스플래시 이미지 교체 방법은 [deploy/iso/assets/README.md](deploy/iso/assets/README.md)를 참고하십시오.

## 저장소 구조

```text
cmd/api/         비특권 HTTP/WebSocket API 서버 (Go)
cmd/agent/       루트 권한 시스템 에이전트 (Go, Unix 도메인 소켓)
internal/        인증, 저장소, 공유, 네트워크, 방화벽, TLS, 보안, 백업, 패키징 모듈
web/             웹 관리 UI (React, TypeScript, Coss UI, Tailwind CSS)
deploy/          systemd 유닛, .deb/APT 저장소 빌더, UEFI 설치 ISO 구성
docs/            상세 개발 및 아키텍처 문서
```

## 문서

- [아키텍처 및 상세 개발 문서](docs/development.md)
- [개발 계획 및 진행 현황](PLAN.md)

## 라이선스

SatronixOS 자체 소스 코드는 [Apache License 2.0](LICENSE)으로 배포됩니다. 서드파티 의존성의 라이선스 고지는 [`deploy/licenses/backend-dependencies.txt`](deploy/licenses/backend-dependencies.txt) 및 [`web/public/licenses/dependencies.txt`](web/public/licenses/dependencies.txt)에서 확인할 수 있습니다.
