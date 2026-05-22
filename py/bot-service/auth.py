"""
auth.py — JWT token helpers and TLS credential builders for Python.

── JWT in Python gRPC ────────────────────────────────────────────────────────

Python gRPC does not have a built-in PerRPCCredentials equivalent, but it
exposes the same mechanism: pass metadata=[(key, value)] per call, or build
a grpc.AuthMetadataPlugin to inject credentials automatically on every call.

grpc.AuthMetadataPlugin is the Python equivalent of Go's PerRPCCredentials:
    class MyPlugin(grpc.AuthMetadataPlugin):
        def __call__(self, context, callback):
            callback([("authorization", "Bearer " + token)], None)

grpc.metadata_call_credentials(plugin) wraps the plugin into a
CallCredentials object that can be composed with channel credentials:
    call_creds   = grpc.metadata_call_credentials(MyPlugin())
    channel_creds = grpc.ssl_channel_credentials(ca_cert)
    combined      = grpc.composite_channel_credentials(channel_creds, call_creds)
    channel       = grpc.secure_channel(addr, combined)

── TLS in Python gRPC ────────────────────────────────────────────────────────

One-way TLS (client verifies server):
    creds = grpc.ssl_channel_credentials(root_certificates=ca_cert_pem)
    channel = grpc.secure_channel(addr, creds)

mTLS (both sides verify):
    creds = grpc.ssl_channel_credentials(
        root_certificates=ca_cert_pem,
        private_key=client_key_pem,
        certificate_chain=client_cert_pem,
    )

Server-side TLS:
    creds = grpc.ssl_server_credentials(
        [(server_key_pem, server_cert_pem)],
        root_certificates=ca_cert_pem,   # set for mTLS
        require_client_auth=True,        # set for mTLS
    )
"""

import os
import time as _time

import grpc
import jwt as pyjwt  # PyJWT

# ── Constants ────────────────────────────────────────────────────────────────

JWT_SECRET  = "learngrpc-demo-secret-do-not-use-in-prod"  # must match Go
JWT_ALGO    = "HS256"

# Resolve certs relative to repo root (two levels up from py/bot-service/).
_HERE     = os.path.dirname(__file__)
_CERTS    = os.path.join(_HERE, "..", "..", "certs")

CA_CERT   = os.path.join(_CERTS, "ca.crt")
SERVER_CRT = os.path.join(_CERTS, "server.crt")
SERVER_KEY = os.path.join(_CERTS, "server.key")
CLIENT_CRT = os.path.join(_CERTS, "client.crt")
CLIENT_KEY = os.path.join(_CERTS, "client.key")


# ── JWT helpers ───────────────────────────────────────────────────────────────

def issue_token(user_id: str, roles: list, ttl_seconds: int = 3600) -> str:
    """Create a signed JWT. Mirrors auth.IssueToken in Go."""
    payload = {
        "sub":   user_id,
        "roles": roles,
        "iss":   "learngrpc-chat",
        "iat":   int(_time.time()),
        "exp":   int(_time.time()) + ttl_seconds,
    }
    return pyjwt.encode(payload, JWT_SECRET, algorithm=JWT_ALGO)


def validate_token(token: str) -> dict:
    """Validate and decode a JWT. Raises jwt.InvalidTokenError on failure."""
    return pyjwt.decode(token, JWT_SECRET, algorithms=[JWT_ALGO])


# ── AuthMetadataPlugin ────────────────────────────────────────────────────────

class JWTPlugin(grpc.AuthMetadataPlugin):
    """
    Injects a Bearer token into every RPC call automatically.
    Python equivalent of Go's PerRPCCredentials interface.
    """
    def __init__(self, token: str):
        self._token = token

    def __call__(self, context, callback):
        # callback(metadata, error) — call with None error on success.
        callback([("authorization", f"Bearer {self._token}")], None)


# ── Channel credential builders ───────────────────────────────────────────────

def _read(path: str) -> bytes:
    with open(path, "rb") as f:
        return f.read()


def _certs_exist() -> bool:
    return all(os.path.exists(p) for p in [CA_CERT, SERVER_CRT, SERVER_KEY])


def client_channel_credentials(token: str | None = None) -> grpc.ChannelCredentials | None:
    """
    Returns composite credentials (mTLS + JWT) if certs exist, else None.
    Callers fall back to insecure_channel when this returns None.
    """
    if not _certs_exist():
        return None

    # mTLS: client presents its cert; verifies server against CA.
    tls_creds = grpc.ssl_channel_credentials(
        root_certificates=_read(CA_CERT),
        private_key=_read(CLIENT_KEY)    if os.path.exists(CLIENT_KEY)  else None,
        certificate_chain=_read(CLIENT_CRT) if os.path.exists(CLIENT_CRT) else None,
    )

    if token is None:
        return tls_creds

    # Compose TLS + JWT into a single ChannelCredentials.
    call_creds = grpc.metadata_call_credentials(JWTPlugin(token))
    return grpc.composite_channel_credentials(tls_creds, call_creds)


def server_credentials() -> grpc.ServerCredentials | None:
    """
    Returns mTLS ServerCredentials if certs exist, else None.
    """
    if not _certs_exist():
        return None

    return grpc.ssl_server_credentials(
        [(
            _read(SERVER_KEY),
            _read(SERVER_CRT),
        )],
        root_certificates=_read(CA_CERT),
        require_client_auth=True,   # mTLS: reject clients without a cert
    )
