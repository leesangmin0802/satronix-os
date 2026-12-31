import { useCallback, useEffect, useState } from "react";
import { App } from "./App";
import { FileManagerPage } from "./file-manager";
import { AuthError, AuthLayout, authRequest, FirstPasswordScreen, LoginScreen, LogoutButton, updateAdminProfile, type SessionInfo } from "./auth";
import { SetupWizard } from "./setup-wizard";
import { Spinner } from "./components/ui/spinner";
import { Button } from "./components/ui/button";
import { Card, CardPanel } from "./components/ui/card";
import { ko } from "./messages";
import { PowerTransitionOverlay, isPowerTransitionActive } from "./power-screen";

const signedOut: SessionInfo = { authenticated: false, mustChangePassword: false };

export function AuthRoot() {
  const [session, setSession] = useState<SessionInfo | null>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const expireSession = useCallback(() => {
    if (isPowerTransitionActive()) return;
    setSession(signedOut);
  }, []);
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

  // A second tab may complete initialization while this one still shows setup.
  // Recheck the server and discard stale results after this tab leaves setup.
  useEffect(() => {
    if (!session?.authenticated || !session.mustChangePassword) return;
    const controller = new AbortController();
    let running = false;
    async function recheck() {
      if (running) return;
      running = true;
      try {
        const state = await authRequest("session", undefined, AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]));
        if (!controller.signal.aborted) {
          setSession((current) => current?.authenticated && current.mustChangePassword ? state : current);
        }
      } catch {
        // A temporary network interruption cannot grant access to management pages.
      } finally { running = false; }
    }
    const interval = window.setInterval(() => void recheck(), 5000);
    window.addEventListener("focus", recheck);
    window.addEventListener("pageshow", recheck);
    return () => {
      controller.abort();
      window.clearInterval(interval);
      window.removeEventListener("focus", recheck);
      window.removeEventListener("pageshow", recheck);
    };
  }, [session?.authenticated, session?.mustChangePassword]);

  async function login(username: string, password: string) { setSession(await authRequest("login", { username, password })); }
  async function changePassword(current: string, replacement: string) {
    const initial = session?.mustChangePassword === true;
    try {
      const next = await authRequest(initial ? "initial-password" : "password", { currentPassword: current, newPassword: replacement });
      if (initial) window.location.hash = "#/dashboard";
      setSession(next);
    } catch (error) {
      if (error instanceof AuthError) {
        if (error.code === "authentication_required") setSession(signedOut);
        if (error.code === "initial_password_completed" || error.code === "password_change_required") {
          setSession(await authRequest("session"));
          return;
        }
      }
      throw error;
    }
  }
  async function updateProfile(email: string, description: string) {
    setSession(await updateAdminProfile(email, description));
  }
  async function logout() {
    try { setSession(await authRequest("logout", {})); }
    catch (error) { if (error instanceof AuthError && error.code === "authentication_required") setSession(signedOut); else throw error; }
  }

  let view;
  if (session == null) {
    view = <AuthLayout><Card className="auth-card"><CardPanel className="auth-status" role="status">{failed ? <><p>{ko.authUnavailable}</p><Button variant="outline" onClick={() => { setFailed(false); setAttempt((value) => value + 1); }}>{ko.retry}</Button></> : <><Spinner className="size-8" aria-hidden="true"/><span className="auth-loading-bar" aria-hidden="true" /><p>{ko.authChecking}</p></>}</CardPanel></Card></AuthLayout>;
  } else if (!session.authenticated) {
    view = <LoginScreen onLogin={login} />;
  } else if (session.mustChangePassword) {
    view = <FirstPasswordScreen onPasswordChange={changePassword} onLogout={logout} />;
  } else if (session.fileUser) {
    view = <main className="content"><div className="file-user-heading"><span>{session.username}</span><LogoutButton onLogout={logout} /></div><FileManagerPage fileUser /></main>;
  } else if (session.setupCompleted === false) {
    view = <SetupWizard onComplete={(next) => { window.location.hash = "#/dashboard"; setSession(next); }} onLogout={logout} onSessionExpired={expireSession} />;
  } else {
    view = <App admin={{ session, onPasswordChange: changePassword, onLogout: logout, onProfileUpdate: updateProfile }} onSessionExpired={expireSession} />;
  }
  return (
    <>
      {view}
      <PowerTransitionOverlay />
    </>
  );
}
