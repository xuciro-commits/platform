import { t } from "../i18n";
import type { Api } from "./contract";
import { HostRefusal, refusal, request } from "./request";
import { currentSession, requireSession, startSession, type Session } from "./session";

const pending = "platform:sign-in";
const scope = "openid email profile";

const endpoint = (issuer: string, name: string) => `${new URL(issuer).pathname.replace(/\/?$/, "/")}oidc/${name}`;
const encoded = (bytes: ArrayBuffer | Uint8Array) =>
  btoa(String.fromCharCode(...new Uint8Array(bytes))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
const random = () => encoded(crypto.getRandomValues(new Uint8Array(32)));
const returnTo = () => `${location.origin}/`;

async function exchange(issuer: string, form: Record<string, string>): Promise<Session> {
  const session = currentSession();
  const response = await fetch(endpoint(issuer, "token"), {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams(form),
  });
  const answer = await response.json().catch(() => ({})) as { access_token?: string; error?: string; error_description?: string };
  if (!response.ok || !answer.access_token) throw new HostRefusal(response.status, answer.error ?? "", answer.error_description ?? "");
  const token = answer.access_token;
  requireSession(session);
  const identityResponse = await fetch("/v1/auth/me", { cache: "no-store", headers: { authorization: `Bearer ${token}` } });
  if (!identityResponse.ok) throw refusal(identityResponse.status, await identityResponse.json().catch(() => null));
  const identity = await identityResponse.json() as Api.IdentityEntry;
  requireSession(session);
  return { token, tenant: identity.invitations.length ? "" : identity.workspaces[0]?.id ?? "" };
}

export function signInWithPassword(sign: Api.SignIn, username: string, password: string) {
  return exchange(sign.issuer ?? "", { grant_type: "password", client_id: sign.client ?? "", username, password, scope });
}

export function requestEmailCode(email: string) {
  return request<Api.EmailCodeAnswer>("/v1/auth/email/code", { body: { email } });
}

export function verifyEmailCode(email: string, code: string) {
  return request<Api.AuthSession>("/v1/auth/email/verify", { body: { email, code } });
}

export function reviewOnboardingPackage(body: Api.OnboardingPackageReviewRequest) {
  return request<Api.OnboardingPackageReviewAnswer>("/v1/onboarding/packages/review", { body });
}

export function createWorkspace(body: Api.CreateWorkspaceRequest) {
  return request<Api.CreateWorkspaceAnswer>("/v1/onboarding/workspaces", { body });
}

export function importWorkspace(archive: Blob) {
  return request<Api.ImportWorkspaceAnswer>("/v1/onboarding/workspaces/import", { body: archive });
}

export function enterVerifiedSession(answer: Api.AuthSession) {
  const token = answer.token ?? "";
  const tenant = "";
  startSession({ token, tenant });
}

export async function startSingleSignOn(sign: Api.SignIn) {
  const verifier = random();
  const state = random();
  sessionStorage.setItem(pending, JSON.stringify({ verifier, state, back: location.pathname + location.search + location.hash }));
  const challenge = encoded(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier)));
  const query = new URLSearchParams({
    response_type: "code", client_id: sign.client ?? "", redirect_uri: returnTo(), scope, state,
    code_challenge: challenge, code_challenge_method: "S256",
  });
  location.assign(`${endpoint(sign.issuer ?? "", "authorize")}?${query}`);
}

export function returningFromSingleSignOn() {
  const params = new URLSearchParams(location.search);
  return params.has("code") && params.has("state") && sessionStorage.getItem(pending) !== null;
}

export async function finishSingleSignOn(sign: Api.SignIn): Promise<{ session: Session; back: string }> {
  const params = new URLSearchParams(location.search);
  const saved = JSON.parse(sessionStorage.getItem(pending) ?? "{}") as { verifier?: string; state?: string; back?: string };
  sessionStorage.removeItem(pending);
  if (!saved.verifier || params.get("state") !== saved.state) throw new HostRefusal(400, "state", "");
  const session = await exchange(sign.issuer ?? "", {
    grant_type: "authorization_code", client_id: sign.client ?? "", code: params.get("code") ?? "",
    redirect_uri: returnTo(), code_verifier: saved.verifier,
  });
  return { session, back: saved.back || "/" };
}

export async function signInDevelopment(token: string, tenant: string): Promise<Session> {
  const active = currentSession();
  const response = await fetch("/v1/auth/me", { headers: { authorization: `Bearer ${token}` }, cache: "no-store" });
  if (!response.ok) throw refusal(response.status, await response.json().catch(() => null));
  const identity = await response.json() as Api.IdentityEntry;
  requireSession(active);
  return {token, tenant: identity.workspaces.some((workspace) => workspace.id === tenant) ? tenant : ""};
}

export function signInReasonOf(problem: unknown): string {
  if (problem instanceof Error && "status" in problem && "code" in problem) {
    const ref = problem as { status?: number; code?: string };
    if ((ref.status === 400 || ref.status === 401) && ref.code !== "state") {
      return t("The email or password is not right.");
    }
  }
  return t("Sign-in did not finish. Try again.");
}
