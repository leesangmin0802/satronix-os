import { Input } from "./components/ui/input";
import { useState, type FormEvent, type ReactNode } from "react";
import { CircleAlert, Eye, EyeOff, LockKeyhole, LogOut, User } from "lucide-react";
import { Button } from "./components/ui/button";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { brandLogoUrl } from "./brand";
import { ko } from "./messages";
import { ThemePresetMenu, ThemeToggle } from "./theme";

export type SessionInfo = {
  authenticated: boolean;
  username?: string;
  email?: string;
  description?: string;
  mustChangePassword: boolean;
  setupCompleted?: boolean;
  fileUser?: boolean;
};
export type ActiveSession = {
  id: string;
  current: boolean;
  createdAt: string;
  expiresAt: string;
  remoteIp: string;
  userAgent: string;
};
export type AdminActions = {
  session: SessionInfo;
  onPasswordChange: (current: string, replacement: string) => Promise<void>;
  onLogout: () => Promise<void>;
  onProfileUpdate?: (email: string, description: string) => Promise<void>;
};

export class AuthError extends Error {
  constructor(readonly code: string, readonly retryAfter: number = 0) { super(code); }
}

export async function authRequest(path: string, body?: object, signal?: AbortSignal, method?: "GET" | "POST" | "PUT"): Promise<SessionInfo> {
  const response = await fetch(`/api/auth/${path}`, {
    method: method ?? (body ? "POST" : "GET"),
    cache: "no-store",
    credentials: "same-origin",
    headers: body ? { "Content-Type": "application/json", "X-Satronix-Request": "1" } : undefined,
    body: body ? JSON.stringify(body) : undefined,
    signal: signal ?? AbortSignal.timeout(10000),
  });
  if (!response.headers.get("content-type")?.includes("application/json")) throw new AuthError("authentication_unavailable");
  const data = await response.json();
  if (!response.ok) throw new AuthError(typeof data?.code === "string" ? data.code : "authentication_unavailable", Number(response.headers.get("Retry-After")) || 0);
  if (typeof data?.authenticated !== "boolean" || typeof data.mustChangePassword !== "boolean" || (data.authenticated && typeof data.username !== "string")) throw new AuthError("authentication_unavailable");
  return data;
}

export async function updateAdminProfile(email: string, description: string): Promise<SessionInfo> {
  return authRequest("profile", { email, description }, undefined, "PUT");
}

export async function fetchAdminSessions(signal?: AbortSignal): Promise<ActiveSession[]> {
  const response = await fetch("/api/auth/sessions", {
    cache: "no-store",
    credentials: "same-origin",
    signal: signal ?? AbortSignal.timeout(10000),
  });
  if (!response.headers.get("content-type")?.includes("application/json")) throw new AuthError("authentication_unavailable");
  const data = await response.json();
  if (!response.ok) throw new AuthError(typeof data?.code === "string" ? data.code : "authentication_unavailable");
  return Array.isArray(data) ? data : [];
}

export async function revokeOtherSessions(): Promise<{ revoked: number }> {
  const response = await fetch("/api/auth/logout-others", {
    method: "POST",
    cache: "no-store",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
    body: "{}",
    signal: AbortSignal.timeout(10000),
  });
  if (!response.headers.get("content-type")?.includes("application/json")) throw new AuthError("authentication_unavailable");
  const data = await response.json();
  if (!response.ok) throw new AuthError(typeof data?.code === "string" ? data.code : "authentication_unavailable");
  return { revoked: Number(data?.revoked) || 0 };
}

function messageFor(error: unknown, passwordChange = false): string {
  if (!(error instanceof AuthError)) return ko.authUnavailable;
  switch (error.code) {
    case "invalid_credentials": return passwordChange ? ko.currentPasswordIncorrect : ko.invalidCredentials;
    case "invalid_password": return ko.passwordRequirements;
    case "invalid_profile": return ko.invalidProfile;
    case "login_locked": return error.retryAfter > 0 ? `${ko.loginLocked} ${error.retryAfter}${ko.secondsRetry}` : ko.loginLocked;
    case "authentication_required": return ko.sessionExpired;
    default: return ko.authUnavailable;
  }
}

export function AuthLayout({ children }: { children: ReactNode }) {
  const insecure = typeof window === "undefined" || window.location.protocol === "http:";
  return <main className="auth-layout">
    <div className="auth-topbar">
      <ThemePresetMenu />
      <ThemeToggle compact />
    </div>
    <div className="auth-shell">
      <div className="auth-brand-header">
        <div className="auth-brand"><img src={brandLogoUrl} alt={ko.product} /></div>
      </div>
      {children}
      {insecure && <div className="auth-http-notice"><CircleAlert size={15} aria-hidden="true" /><span>{ko.httpWarning}</span></div>}
    </div>
  </main>;
}

function FormMessage({ error, success }: { error?: string; success?: string }) {
  return <>{error && <p className="auth-form-error" role="alert"><CircleAlert size={15} aria-hidden="true" />{error}</p>}{success && <p className="auth-form-success" role="status">{success}</p>}</>;
}

export function LoginScreen({ onLogin }: { onLogin: (username: string, password: string) => Promise<void> }) {
  const [username, setUsername] = useState("admin");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError("");
    try { await onLogin(username, password); }
    catch (failure) { setError(messageFor(failure)); }
    finally { setPassword(""); setShowPassword(false); setBusy(false); }
  }
  return <AuthLayout><Card className="auth-card">
    <CardHeader>
      <CardTitle render={<h1 />}>{ko.login}</CardTitle>
    </CardHeader>
    <CardPanel><form className="auth-form" onSubmit={submit}>
      <label className="auth-field">
        <span>{ko.loginUserId}</span>
        <div className="auth-input-shell">
          <User size={15} className="auth-input-icon" aria-hidden="true" />
          <Input className="auth-input" type="text" autoComplete="username" value={username} onChange={(event) => setUsername(event.target.value)} maxLength={128} required disabled={busy} />
        </div>
      </label>
      <label className="auth-field">
        <span>{ko.password}</span>
        <div className="auth-input-shell has-toggle">
          <LockKeyhole size={15} className="auth-input-icon" aria-hidden="true" />
          <Input
            className="auth-input"
            type={showPassword ? "text" : "password"}
            autoComplete="current-password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            maxLength={512}
            required
            disabled={busy}
          />
          <button
            type="button"
            className="auth-visibility-btn"
            aria-label={showPassword ? ko.hidePassword : ko.showPassword}
            onClick={() => setShowPassword((prev) => !prev)}
            disabled={busy}
          >
            {showPassword ? <EyeOff size={15} aria-hidden="true" /> : <Eye size={15} aria-hidden="true" />}
          </button>
        </div>
      </label>
      <FormMessage error={error} />
      <Button type="submit" size="xl" loading={busy} className="auth-submit">{ko.login}</Button>
    </form></CardPanel>
  </Card></AuthLayout>;
}

export function PasswordForm({ onPasswordChange, firstLogin = false }: { onPasswordChange: AdminActions["onPasswordChange"]; firstLogin?: boolean }) {
  const [current, setCurrent] = useState("");
  const [replacement, setReplacement] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [error, setError] = useState("");
  const [success, setSuccess] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSuccess("");
    if (Array.from(replacement).length < 15 || Array.from(replacement).length > 128 || replacement === current) { setError(ko.passwordRequirements); return; }
    if (replacement !== confirmation) { setError(ko.passwordMismatch); return; }
    setBusy(true);
    setError("");
    try { await onPasswordChange(current, replacement); setSuccess(ko.passwordChanged); }
    catch (failure) { setError(messageFor(failure, true)); }
    finally { setCurrent(""); setReplacement(""); setConfirmation(""); setBusy(false); }
  }
  return <form className="auth-form password-form" onSubmit={submit}>
    <label className="auth-field"><span>{ko.currentPassword}</span><Input className="auth-input" type="password" autoComplete="current-password" value={current} onChange={(event) => setCurrent(event.target.value)} required maxLength={512} disabled={busy} /></label>
    <label className="auth-field"><span>{ko.newPassword}</span><Input className="auth-input" type="password" autoComplete="new-password" value={replacement} onChange={(event) => setReplacement(event.target.value)} required maxLength={256} disabled={busy} aria-describedby="password-requirements" /></label>
    <label className="auth-field"><span>{ko.confirmPassword}</span><Input className="auth-input" type="password" autoComplete="new-password" value={confirmation} onChange={(event) => setConfirmation(event.target.value)} required maxLength={256} disabled={busy} /></label>
    <p className="auth-password-hint" id="password-requirements">{ko.passwordRequirements}</p>
    <FormMessage error={error} success={success} />
    <Button type="submit" size={firstLogin ? "xl" : "lg"} loading={busy} className={firstLogin ? "auth-submit" : "password-submit"}>{firstLogin ? ko.changeAndContinue : ko.changePassword}</Button>
  </form>;
}

export function LogoutButton({ onLogout, size = "default" }: { onLogout: AdminActions["onLogout"]; size?: "sm" | "default" | "lg" }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function logout() {
    setBusy(true);
    setError("");
    try { await onLogout(); }
    catch (failure) { setError(messageFor(failure)); }
    finally { setBusy(false); }
  }
  return <><Button variant="outline" size={size} loading={busy} onClick={() => void logout()}><LogOut size={14} aria-hidden="true" />{ko.logout}</Button><FormMessage error={error} /></>;
}

export function FirstPasswordScreen({ onPasswordChange, onLogout }: Omit<AdminActions, "session">) {
  return <AuthLayout><Card className="auth-card setup-card">
    <div className="setup-steps" aria-label={ko.wizardTitle}>
      <span className="setup-step active">{ko.wizardStepAccount}</span>
      <span className="setup-step">{ko.wizardStepHostname}</span>
      <span className="setup-step">{ko.wizardStepTime}</span>
      <span className="setup-step">{ko.wizardStepStorage}</span>
    </div>
    <CardHeader><span className="auth-security-icon"><LockKeyhole size={20} aria-hidden="true" /></span><CardTitle render={<h1 />}>{ko.firstPasswordTitle}</CardTitle><p>{ko.firstPasswordDescription}</p></CardHeader>
    <CardPanel><PasswordForm onPasswordChange={onPasswordChange} firstLogin /><div className="auth-footer"><LogoutButton onLogout={onLogout} /></div></CardPanel>
  </Card></AuthLayout>;
}
