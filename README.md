# Moa Server OS

Debian 13 기반 서버 OS 프로젝트. 파일 서버와 Docker 관리를 위한 한국어 웹 관리 화면을 개발하고 있습니다.

개발 계획은 [PLAN.md](PLAN.md), 작업 규칙은 [AGENTS.md](AGENTS.md)를 참고하세요.

## 개발 환경

Go 1.24 이상, Node.js 22.12 이상과 npm, Make가 필요합니다.

```sh
make build
make test
```

API 바이너리는 `build/moa-api`, 웹 빌드 결과는 `web/dist/`에 생성됩니다.

### 로컬 실행

```sh
./build/moa-api
```

API는 기본적으로 `127.0.0.1:8080`에서 실행되며 `GET /api/health`에 응답합니다.

별도 터미널에서 웹 UI를 실행합니다.

```sh
npm --prefix web run preview -- --host 127.0.0.1
```

브라우저에서 `http://127.0.0.1:4173`에 접속하세요. 이 단계의 UI는 서버 상태를 조회하기 전의 기본 화면입니다.

### 화면 설정

시스템 설정의 표시 설정에서 대시보드 메모리와 저장 공간의 단위를 MB, GB, TB로 선택합니다. 단위는 1,000배씩 환산되며 브라우저에 저장됩니다. 사이드바는 메뉴 버튼으로 전체 메뉴와 아이콘 메뉴를 전환할 수 있습니다.

### 로고 교체

최종 로고 이미지를 `web/public/brand/`에 추가한 뒤 `web/src/brand.ts`의 `brandLogoUrl`에 URL을 지정합니다. 예를 들어 `web/public/brand/moa-logo.png`를 추가했다면 `"/brand/moa-logo.png"`로 설정합니다.

## 라이선스

프로젝트 자체 코드는 Apache-2.0입니다. 전체 웹 의존성 및 버전은 `web/package-lock.json`에 기록합니다.

- React, React DOM, React 타입 정의, Vite: MIT
- TypeScript: Apache-2.0
- 웹 빌드 도구의 전이 의존성: MIT, Apache-2.0, MPL-2.0(lightningcss), ISC, BSD-3-Clause

Go API는 Go 표준 라이브러리를 사용합니다.
