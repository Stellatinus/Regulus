// passkeys.ts turns the options the hub sends for a passkey (WebAuthn) into
// the calls of the browser, and the answer back into JSON the hub reads. The
// hub sends base64url strings; navigator.credentials wants bytes, and the
// answer goes back the same way (#50).

// PasskeyCreationOptions is what the hub sends to add a passkey: the public
// key of a WebAuthn registration, as JSON with base64url strings.
export interface PasskeyCreationOptions {
  challenge: string;
  rp?: { id?: string; name?: string };
  user?: { id: string; name?: string; displayName?: string };
  pubKeyCredParams?: { type: "public-key"; alg: number }[];
  timeout?: number;
  excludeCredentials?: { type: "public-key"; id: string; transports?: string[] }[];
  authenticatorSelection?: {
    residentKey?: string;
    requireResidentKey?: boolean;
    userVerification?: string;
    authenticatorAttachment?: string;
  };
  attestation?: string;
  hints?: string[];
}

// PasskeyRequestOptions is what the hub sends to sign in with a passkey.
export interface PasskeyRequestOptions {
  challenge: string;
  rpId?: string;
  timeout?: number;
  allowCredentials?: { type: "public-key"; id: string; transports?: string[] }[];
  userVerification?: string;
  hints?: string[];
}

// PasskeyCredentialJSON is the browser's answer in the form the hub reads.
export interface PasskeyCredentialJSON {
  id: string;
  rawId: string;
  type: string;
  response: Record<string, string | string[]>;
  clientExtensionResults: Record<string, unknown>;
  authenticatorAttachment?: string | null;
}

// PasskeyUnsupportedError says the browser has no WebAuthn.
export class PasskeyUnsupportedError extends Error {
  constructor() {
    super("this browser cannot use passkeys");
    this.name = "PasskeyUnsupportedError";
  }
}

const bytesToB64url = (b: ArrayBuffer): string => {
  const bytes = new Uint8Array(b);
  let raw = "";
  for (const x of bytes) raw += String.fromCharCode(x);
  return btoa(raw).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
};

const b64urlToBytes = (s: string): Uint8Array => {
  const base = s.replace(/-/g, "+").replace(/_/g, "/");
  const padded = base + "=".repeat((4 - (base.length % 4)) % 4);
  const raw = atob(padded);
  const bytes = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i);
  return bytes;
};

const supported = (): boolean =>
  typeof window !== "undefined" &&
  typeof navigator !== "undefined" &&
  typeof navigator.credentials !== "undefined" &&
  typeof window.PublicKeyCredential !== "undefined";

// createPasskey adds a passkey: navigator.credentials.create().
export async function createPasskey(
  options: PasskeyCreationOptions,
): Promise<PasskeyCredentialJSON> {
  if (!supported()) throw new PasskeyUnsupportedError();
  if (!options.user) throw new Error("the hub sent no user for the passkey");
  const user = options.user;
  const publicKey = {
    ...options,
    challenge: b64urlToBytes(options.challenge),
    user: { ...user, id: b64urlToBytes(user.id) },
    excludeCredentials: options.excludeCredentials?.map((c) => ({
      ...c,
      id: b64urlToBytes(c.id),
    })),
  } as unknown as PublicKeyCredentialCreationOptions;
  const credential = (await navigator.credentials.create({
    publicKey,
  })) as PublicKeyCredential | null;
  if (!credential) throw new Error("no passkey was made");
  const response = credential.response as AuthenticatorAttestationResponse;
  return {
    id: credential.id,
    rawId: bytesToB64url(credential.rawId),
    type: credential.type,
    response: {
      clientDataJSON: bytesToB64url(response.clientDataJSON),
      attestationObject: bytesToB64url(response.attestationObject),
      transports: response.getTransports?.() ?? [],
    },
    clientExtensionResults: credential.getClientExtensionResults() as unknown as Record<string, unknown>,
    authenticatorAttachment: credential.authenticatorAttachment,
  };
}

// getPasskey signs in with a passkey: navigator.credentials.get(). The
// account is chosen by the authenticator, so no name is sent.
export async function getPasskey(
  options: PasskeyRequestOptions,
): Promise<PasskeyCredentialJSON> {
  if (!supported()) throw new PasskeyUnsupportedError();
  const publicKey = {
    ...options,
    challenge: b64urlToBytes(options.challenge),
    allowCredentials: options.allowCredentials?.map((c) => ({
      ...c,
      id: b64urlToBytes(c.id),
    })),
  } as unknown as PublicKeyCredentialRequestOptions;
  const credential = (await navigator.credentials.get({
    publicKey,
  })) as PublicKeyCredential | null;
  if (!credential) throw new Error("no passkey answered");
  const response = credential.response as AuthenticatorAssertionResponse;
  return {
    id: credential.id,
    rawId: bytesToB64url(credential.rawId),
    type: credential.type,
    response: {
      clientDataJSON: bytesToB64url(response.clientDataJSON),
      authenticatorData: bytesToB64url(response.authenticatorData),
      signature: bytesToB64url(response.signature),
      userHandle: response.userHandle ? bytesToB64url(response.userHandle) : "",
    },
    clientExtensionResults: credential.getClientExtensionResults() as unknown as Record<string, unknown>,
    authenticatorAttachment: credential.authenticatorAttachment,
  };
}
