# SatronixOS

**브라우저로 쉽게 관리하는 오픈소스 개인·소규모 서버 운영체제**

![Version](https://img.shields.io/badge/현재_배포-0.1_dev-blue)
![Base](https://img.shields.io/badge/기반-Debian_13-a81d33)
![Arch](https://img.shields.io/badge/지원-x86__64_%7C_ARM64_(UEFI)-4b5563)
![License](https://img.shields.io/badge/라이선스-Apache_2.0-green)

SatronixOS는 복잡한 리눅스 명령어를 몰라도 **웹 브라우저 화면만으로 파일 서버, 저장소(RAID), 백업, Docker 앱, 보안 설정을 한곳에서 관리**할 수 있는 서버 운영체제입니다.  
남는 PC나 미니 PC, ARM 보드에 설치해 나만의 NAS·홈 서버로 바로 사용할 수 있습니다.

> **안내:** 현재 공개 다운로드 가능한 버전은 **`0.1 dev`** 입니다.  
> 각 버전별 자세한 설명과 변경 사항은 [버전별 안내](docs/releases/README.md)에서 확인할 수 있습니다.

---

## 다운로드 (`0.1 dev`)

사용 중인 컴퓨터 아키텍처에 맞는 설치 파일(ISO)을 받아 USB 드라이브에 기록하세요.

| 사용 환경 | 다운로드 |
| --- | --- |
| **일반 PC / 서버 (`amd64` UEFI)** | [satronix-os-0.1.0-dev-amd64.iso](https://github.com/leesangmin0802/satronix-os/releases/download/v0.1.0-dev/satronix-os-0.1.0-dev-amd64.iso) |
| **ARM64 서버 / Apple Silicon VM (`arm64` UEFI)** | [satronix-os-0.1.0-dev-arm64.iso](https://github.com/leesangmin0802/satronix-os/releases/download/v0.1.0-dev/satronix-os-0.1.0-dev-arm64.iso) |

- Debian 13에 패키지로만 설치하려면 [0.1 dev 상세 페이지](docs/releases/v0.1-dev.md)의 `.deb` 다운로드 링크와 파일 무결성(SHA-256) 값을 확인하세요.
- 전체 릴리스 목록은 [GitHub Releases](https://github.com/leesangmin0802/satronix-os/releases)에서 볼 수 있습니다.

---

## 버전별 안내

| 버전 | 상태 | 설명 |
| --- | --- | --- |
| **[0.1 dev](docs/releases/v0.1-dev.md)** | **현재 배포 중** | 첫 공개 개발자 버전 (ISO · `.deb` 제공, 설치·저장소·공유·보안·백업 통합) |
| **[0.2 dev](docs/releases/v0.2-dev.md)** | 개발 중 (ISO 미배포) | 웹 관리 화면 개편 및 편의 기능 강화 (빠른 이동, 전원·서비스 제어, 부하 지표 등) |

모든 버전 목록은 [버전별 안내 인덱스](docs/releases/README.md)에 정리되어 있습니다.

---

## SatronixOS로 할 수 있는 일

- **내 파일 저장 및 공유**  
  공유 폴더를 만들고 Windows·macOS·Linux에서 바로 연결(SMB)하거나, SFTP·웹 브라우저 파일 관리자로 어디서나 파일을 올리고 내려받을 수 있습니다.
- **디스크 관리와 데이터 보호 (RAID · 백업)**  
  여러 디스크를 묶어 RAID 1·5·6으로 보호하고, 고장 난 디스크 상태를 미리 확인(SMART)할 수 있습니다. 외장 디스크에 암호화된 자동 백업과 복원도 지원합니다.
- **원클릭에 가까운 앱·컨테이너 관리**  
  웹 화면에서 필요한 서버 프로그램을 검색·설치·업데이트하고, Docker 컨테이너와 이미지까지 함께 관리할 수 있습니다.
- **안심하고 여는 원격 접속과 보안**  
  고정 IP 설정, `satronix.local` 간편 주소, 방화벽, HTTPS(Let's Encrypt 지원), 보안 점검과 자동 보안 업데이트를 기본으로 제공합니다.
- **한눈에 보는 서버 상태**  
  CPU·메모리·네트워크·저장소 사용량과 접속 중인 기기, 시스템 로그를 실시간으로 확인합니다. 라이트/다크 모드를 모두 지원합니다.

---

## 시작하는 방법

1. **설치 USB 만들기**  
   위에서 받은 ISO 파일을 Rufus, balenaEtcher 같은 도구로 USB 드라이브에 기록합니다.
2. **부팅 후 설치**  
   서버를 USB로 부팅한 뒤 화면 안내에 따라 설치할 디스크를 선택하고 설치를 마칩니다.
3. **웹 화면 접속 및 초기 설정**  
   재부팅 후 화면에 표시되는 주소(`http://<서버IP>:8080` 또는 `http://satronix.local:8080`)를 브라우저에서 엽니다.
   - 초기 관리자 계정: `admin` / `admin`
   - 첫 로그인 시 보안을 위해 **비밀번호를 먼저 변경**한 뒤 초기 설정 마법사를 따라 완료하면 바로 사용할 수 있습니다.

> **참고:** 초기 관리자 계정은 웹 관리 화면 전용이며, SSH나 파일 공유 로그인에는 사용할 수 없습니다. 파일 공유용 계정은 관리 화면의 사용자 메뉴에서 따로 만들어 주세요.

---

## 권장 환경

- **지원 방식**: 64비트 UEFI 부팅 지원 PC·서버 (`amd64` 또는 `arm64`)
- **기반 OS**: Debian 13 (`trixie`)
- **저장소**: OS 설치용 디스크 1개 + 데이터 저장용 디스크(선택)
- **네트워크**: 유선 LAN 연결 권장 (초기 설정 시 자동으로 IP를 받아옵니다)

---

## 자주 묻는 질문

**Q. 설치 후 서버 주소를 모르겠어요.**  
재부팅 후 모니터 화면에 `http://<서버IP>:8080`이 표시됩니다. 같은 공유기(로컬 네트워크) 안이라면 `http://satronix.local:8080`으로도 접속할 수 있습니다.

**Q. 아직 개발 버전(`0.1 dev`)인데 실제 데이터를 넣어도 되나요?**  
`0.1 dev`는 공개 테스트를 위한 개발자 프리뷰입니다. 중요한 데이터는 반드시 별도의 백업본을 유지한 상태에서 사용해 주세요.

**Q. 문제를 발견하거나 기능을 제안하고 싶어요.**  
[GitHub Issues](https://github.com/leesangmin0802/satronix-os/issues)에 증상이나 사용 환경(`amd64`/`arm64`, 버전)을 함께 남겨 주세요.

---

## 라이선스 및 기타 문서

- **라이선스**: [Apache License 2.0](LICENSE) (서드파티 고지: [백엔드](deploy/licenses/backend-dependencies.txt) · [웹 UI](web/public/licenses/dependencies.txt))
- **소스 빌드 · 개발자 문서**: 직접 빌드하거나 기여하고 싶다면 [개발 및 아키텍처 문서](docs/development.md)와 [개발 로드맵](PLAN.md)을 참고하세요.
