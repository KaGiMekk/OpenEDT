import { useCallback, useEffect, useState } from "react";
import type { User, UserManager } from "oidc-client-ts";

const webEnv = (import.meta as ImportMeta & { env: Record<string, string | undefined> }).env;
const authority = webEnv.VITE_OPENEDT_OIDC_ISSUER?.trim() ?? "";
const clientID = webEnv.VITE_OPENEDT_OIDC_CLIENT_ID?.trim() ?? "";
const scope = webEnv.VITE_OPENEDT_OIDC_SCOPE?.trim() || "openid profile email";
const redirectURI = webEnv.VITE_OPENEDT_OIDC_REDIRECT_URI?.trim() || `${window.location.origin}/auth/callback`;
const postLogoutRedirectURI = webEnv.VITE_OPENEDT_OIDC_POST_LOGOUT_REDIRECT_URI?.trim() || window.location.origin;
const oidcEnabled = Boolean(authority && clientID);

let managerPromise: Promise<UserManager | null> | null = null;
let accessToken = "";

export type OpenEDTAuthState = {
  enabled: boolean;
  status: "disabled" | "loading" | "anonymous" | "authenticated" | "error";
  displayName: string;
  email: string;
  message: string;
  signIn: () => Promise<void>;
  signOut: () => Promise<void>;
};

type AuthSnapshot = Omit<OpenEDTAuthState, "signIn" | "signOut">;

export function getOpenEDTAccessToken() {
  return accessToken;
}

export function useOpenEDTAuth(): OpenEDTAuthState {
  const [state, setState] = useState<AuthSnapshot>(() => initialState());

  useEffect(() => {
    if (!oidcEnabled) {
      return;
    }

    let active = true;
    let manager: UserManager | null = null;

    const applyUser = (user: User | null) => {
      if (!active) {
        return;
      }
      if (!user || user.expired || !user.access_token) {
        accessToken = "";
        setState(anonymousState());
        return;
      }
      accessToken = user.access_token;
      setState(authenticatedState(user));
    };
    const unloadUser = () => applyUser(null);
    const tokenExpired = () => {
      accessToken = "";
      if (active) {
        setState({
          ...anonymousState(),
          message: "Your session expired. Sign in again."
        });
      }
    };
    const silentRenewError = (error: Error) => {
      if (active) {
        setState({
          ...anonymousState(),
          status: "error",
          message: error.message || "Session renewal failed."
        });
      }
    };

    void (async () => {
      try {
        manager = await getUserManager();
        if (!manager || !active) {
          return;
        }
        manager.events.addUserLoaded(applyUser);
        manager.events.addUserUnloaded(unloadUser);
        manager.events.addAccessTokenExpired(tokenExpired);
        manager.events.addSilentRenewError(silentRenewError);
        await manager.clearStaleState();
        const callbackUser = await processOIDCCallback(manager);
        applyUser(callbackUser ?? (await manager.getUser()));
      } catch (error) {
        accessToken = "";
        if (active) {
          setState({
            ...anonymousState(),
            status: "error",
            message: errorMessage(error)
          });
        }
      }
    })();

    return () => {
      active = false;
      if (manager) {
        manager.events.removeUserLoaded(applyUser);
        manager.events.removeUserUnloaded(unloadUser);
        manager.events.removeAccessTokenExpired(tokenExpired);
        manager.events.removeSilentRenewError(silentRenewError);
      }
    };
  }, []);

  const signIn = useCallback(async () => {
    const manager = await getUserManager();
    if (!manager) {
      return;
    }
    setState((current) => ({ ...current, status: "loading", message: "Redirecting to sign in." }));
    try {
      await manager.signinRedirect({ state: { returnTo: window.location.pathname } });
    } catch (error) {
      setState({
        ...anonymousState(),
        status: "error",
        message: errorMessage(error)
      });
    }
  }, []);

  const signOut = useCallback(async () => {
    const manager = await getUserManager();
    if (!manager) {
      return;
    }
    accessToken = "";
    setState((current) => ({ ...current, status: "loading", message: "Signing out." }));
    try {
      await manager.signoutRedirect();
    } catch {
      await manager.removeUser();
      window.location.assign(postLogoutRedirectURI);
    }
  }, []);

  return { ...state, signIn, signOut };
}

async function getUserManager() {
  if (!oidcEnabled) {
    return null;
  }
  if (!managerPromise) {
    managerPromise = import("oidc-client-ts").then(({ UserManager, WebStorageStateStore }) => {
      return new UserManager({
        authority,
        client_id: clientID,
        redirect_uri: redirectURI,
        post_logout_redirect_uri: postLogoutRedirectURI,
        response_type: "code",
        scope,
        automaticSilentRenew: true,
        revokeTokensOnSignout: true,
        loadUserInfo: false,
        userStore: new WebStorageStateStore({
          prefix: "openedt.oidc.",
          store: window.sessionStorage
        })
      });
    });
  }
  return managerPromise;
}

async function processOIDCCallback(manager: UserManager) {
  const params = new URLSearchParams(window.location.search);
  if (!params.has("state")) {
    return null;
  }
  if (params.has("code") || params.has("error")) {
    const user = await manager.signinCallback();
    cleanCallbackURL();
    return user ?? null;
  }
  await manager.signoutCallback();
  cleanCallbackURL();
  return null;
}

function cleanCallbackURL() {
  window.history.replaceState({}, document.title, "/");
}

function initialState() {
  return oidcEnabled
    ? {
        enabled: true,
        status: "loading" as const,
        displayName: "",
        email: "",
        message: "Checking your session."
      }
    : disabledState();
}

function disabledState() {
  return {
    enabled: false,
    status: "disabled" as const,
    displayName: "",
    email: "",
    message: ""
  };
}

function anonymousState() {
  return {
    enabled: true,
    status: "anonymous" as const,
    displayName: "",
    email: "",
    message: ""
  };
}

function authenticatedState(user: User) {
  const email = stringClaim(user.profile.email);
  const displayName =
    stringClaim(user.profile.name) || stringClaim(user.profile.preferred_username) || email || stringClaim(user.profile.sub) || "Signed-in user";
  return {
    enabled: true,
    status: "authenticated" as const,
    displayName,
    email,
    message: ""
  };
}

function stringClaim(value: unknown) {
  return typeof value === "string" ? value.trim() : "";
}

function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : "Authentication failed.";
}
