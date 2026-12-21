# SatronixOS 개발 안내

개발에 필요한 작업 규칙과 프로젝트 구조는 [AGENTS.md](../AGENTS.md), 전체 개발 계획은 [PLAN.md](../PLAN.md)에 정리되어 있습니다.

## 개발 환경

Go 1.24 이상, Node.js 22.12 이상과 npm, Make가 필요합니다.

저장소의 최상위 디렉터리에서 다음 명령을 실행합니다.

```sh
make build
make test
```

API 바이너리는 `build/satronix-api`, 웹 빌드 결과는 `web/dist/`에 생성됩니다.

### 로컬 실행

```sh
./build/satronix-api
```

API는 기본적으로 `127.0.0.1:8080`에서 실행되며 `GET /api/health`에 응답합니다.

별도 터미널에서 웹 UI를 실행합니다.

```sh
npm --prefix web run preview -- --host 127.0.0.1
```

브라우저에서 `http://127.0.0.1:4173`에 접속하면 웹 UI만 별도로 확인할 수 있습니다. API와 웹 UI를 같은 주소에서 제공하려면 `./build/satronix-api -web-root web/dist`로 실행하고 기본 주소인 `http://127.0.0.1:8080`에 접속합니다. Linux 시스템 데이터는 Debian 시험 VM에서 확인합니다.

### Debian 시험 서버 배포

개발 장비에서 대상 아키텍처의 시험 패키지를 생성합니다. `ARCH`는 `amd64` 또는 `arm64`를 사용할 수 있습니다.

```sh
make package ARCH=arm64
```

`build/satronix-test-arm64.tar.gz`를 Debian 13 arm64 시험 VM으로 전송한 뒤 VM 안에서 압축을 해제하고 설치합니다.

```sh
tar -xzf satronix-test-arm64.tar.gz
sudo ./satronix-test-arm64/install-test-server.sh
systemctl status satronix-api.service
```

설치 스크립트는 전용 일반 권한 계정 `satronix-api`와 systemd 서비스로 API 및 웹 UI를 실행합니다. 시험 VM의 주소와 포트 `8080`을 사용해 브라우저에서 접속합니다. `GET /api/health`와 `GET /api/status`에서 API 상태 및 읽기 전용 시스템 정보를 확인할 수 있습니다. 패키지 화면은 `GET /api/packages`에서 Debian 패키지 데이터베이스의 카탈로그 관련 설치 정보를 읽습니다. 패키지 추가 팝업에서 카탈로그 검색 및 외부 `.deb` 파일 선택을 제공하며, 실제 설치는 관리자 인증과 권한 제한 에이전트 개발 후 연동합니다. 관리자 인증이 구현되기 전까지 이 배포 방식은 격리된 시험 환경에서 사용합니다.

### 프런트엔드 설정

- 메모리 용량은 MB, 저장소와 드라이브 용량은 GB로 고정합니다. 1 MB는 1,000,000바이트, 1 GB는 1,000,000,000바이트입니다.
- 로고 이미지는 `web/public/brand/`에 추가하며 `web/src/brand.ts`의 `brandLogoUrl`에서 지정합니다.

## 의존성 라이선스

전체 웹 의존성 및 버전은 [`web/package-lock.json`](../web/package-lock.json)에 기록합니다. 배포되는 UI의 의존성 라이선스는 [`web/public/licenses/dependencies.txt`](../web/public/licenses/dependencies.txt)에 포함합니다.

- [Coss UI](https://github.com/cosscom/ui) — MIT. 사용한 컴포넌트의 라이선스 전문은 [`web/public/licenses/coss-ui.txt`](../web/public/licenses/coss-ui.txt)에 포함합니다.
- React, React DOM, React 타입 정의, Base UI, clsx, tailwind-merge, Tailwind CSS, Vite — MIT
- TypeScript, class-variance-authority — Apache-2.0
- Lucide React — ISC
- 웹 빌드 도구의 전이 의존성 — MIT, Apache-2.0, MPL-2.0(lightningcss), ISC, BSD-3-Clause, 0BSD, BlueOak-1.0.0

[Mosaic](https://cruip.com/demos/mosaic/)은 레이아웃 설계 참고용입니다. 해당 템플릿의 소스 코드와 디자인 자산은 프로젝트에 포함하지 않습니다.

Go API는 Go 표준 라이브러리를 사용합니다.
