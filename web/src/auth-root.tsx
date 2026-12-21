import { useCallback, useEffect, useState } from "react";
import { App } from "./App";
import { AuthError, AuthLayout, authRequest, FirstPasswordScreen, LoginScreen, type SessionInfo } from "./auth";
import { Button } from "./components/ui/button";
import { Card, CardPanel } from "./components/ui/card";
import { ko } from "./messages";

const signedOut: SessionInfo = { authenticated: false, mustChangePassword: false };

export function AuthRoot() {
  const [session, setSession] = useState<SessionInfo | null>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const expireSession = useCallback(() => setSession(signedOut), []);
  useEffect(() => {
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 5000);
    let stopped = false;
    authRequest("session", undefined, controller.signal).then((state) => {
      if (!stopped) setSession(state);
    }).catch(() => {
      if (!stopped) setFailed(true);
    }).finally(() => clearTimeout(timeout));
    return () => { stopped = true; clearTimeout(timeout); controller.abort(); };
  }, [attempt]);

  useEffect(() => { window.scrollTo(0, 0); }, [session?.authenticated, session?.mustChangePassword]);

  async function login(username: string, password: string) { setSession(await authRequest("login", { username, password })); }
  async function changePassword(current: string, replacement: string) {
    try {
      const next = await authRequest("password", { currentPassword: current, newPassword: replacement });
      if (session?.mustChangePassword) window.location.hash = "#/dashboard";
      setSession(next);
    }
    catch (error) { if (error instanceof AuthError && error.code === "authentication_required") setSession(signedOut); throw error; }
  }
  async function logout() {
    try { setSession(await authRequest("logout", {})); }
    catch (error) { if (error instanceof AuthError && error.code === "authentication_required") setSession(signedOut); else throw error; }
  }

  if (session == null) return <AuthLayout><Card className="auth-card"><CardPanel className="auth-status" role="status">{failed ? <><p>{ko.authUnavailable}</p><Button variant="outline" onClick={() => { setFailed(false); setAttempt((value) => value + 1); }}>{ko.retry}</Button></> : <><span className="initial-spinner" aria-hidden="true" /><p>{ko.authChecking}</p></>}</CardPanel></Card></AuthLayout>;
  if (!session.authenticated) return <LoginScreen onLogin={login} />;
  if (session.mustChangePassword) return <FirstPasswordScreen onPasswordChange={changePassword} onLogout={logout} />;
  return <App admin={{ session, onPasswordChange: changePassword, onLogout: logout }} onSessionExpired={expireSession} />;
}
