[![Kubewarden Policy Repository](https://github.com/kubewarden/community/blob/main/badges/kubewarden-policies.svg)](https://github.com/kubewarden/community/blob/main/REPOSITORIES.md#policy-scope)
[![Experimental](https://img.shields.io/badge/status-experimental-orange?style=for-the-badge)](https://github.com/kubewarden/community/blob/main/REPOSITORIES.md#experimental)

# Kubewarden policy tls-secret-policy

> **NOTE:** this policy is under development and its settings can still
> change. For now it only checks the leaf certificate of the Secret.

This policy inspects Secrets of type `kubernetes.io/tls` and is meant to reject
the ones whose certificate uses weak cryptographic algorithms.

The policy is written in Go, compiled with the official Go compiler, and runs
as a [WASI policy](https://docs.kubewarden.io/tutorials/writing-policies/wasi/intro-wasi).

## What is inspected

- Only Secrets of type `kubernetes.io/tls` are inspected. All the other
  Secrets are accepted.
- Only the **leaf certificate** is inspected: the first certificate of the
  `tls.crt` entry. The other certificates of the chain are ignored, because
  they are chosen by the certificate authority and are not under the control of
  the owner of the Secret.
- `tls.key` and `ca.crt` are never read.

A TLS Secret is rejected when:

- `tls.crt` is missing or empty, its first PEM block is not a certificate, or
  the certificate cannot be parsed;
- the algorithm of the public key of the leaf certificate is not in
  `allowedKeyAlgorithms`;
- the key is an RSA key smaller than `minimumRsaKeySize`;
- the algorithm used to sign the leaf certificate is not in
  `allowedSignatureAlgorithms`, when that setting is present.

The key and the signature algorithms are independent: for example, a certificate
with an RSA key can be signed by an issuer that uses ECDSA.

The policy reports all the violations at once. Algorithms that the policy
cannot identify, for example X25519 keys or post-quantum algorithms other than
ML-DSA, are always rejected, and the message shows their OID. DSA keys and
signatures, and MD2 and MD5 signatures, are always rejected too. For
signatures, this applies only when `allowedSignatureAlgorithms` is set.

When an algorithm is not allowed, the message lists the allowed ones, in the
order of the settings. Rejection messages never contain Secret data. Examples:

```text
tls.crt: key algorithm ecdsa-p256 is not allowed, allowed key algorithms are: rsa (at least 4096 bits), ecdsa-p384; tls.crt: signature algorithm ecdsa-sha256 is not allowed, allowed signature algorithms are: ecdsa-sha384
tls.crt: RSA key size is 2048 bits, the minimum is 4096 bits
tls.crt: key algorithm unknown (OID 1.3.101.110) is not allowed, allowed key algorithms are: ecdsa-p384, ecdsa-p521
```

The policy does not check the trust chain, the expiration or revocation of the
certificate, nor whether the private key matches the certificate. Compliance
with this policy alone does not guarantee that a TLS connection is
post-quantum secure.

## Settings

The policy has no built-in defaults: the allowlists must be set explicitly.
Algorithms that are not in an allowlist are not allowed.

`allowedSignatureAlgorithms` is optional, because the signature algorithm is
chosen by the certificate authority. When the setting is missing, the signature
algorithm is not checked at all. An empty list is not accepted: remove the
setting to disable the check.

| Setting                      | Description                                                              |
| ---------------------------- | ------------------------------------------------------------------------ |
| `allowedKeyAlgorithms`       | Required. Public key algorithms allowed in the leaf certificate.         |
| `minimumRsaKeySize`          | Minimum size in bits of RSA keys. Required when `rsa` is allowed.        |
| `allowedSignatureAlgorithms` | Optional. Signature algorithms allowed for the leaf certificate.         |

Key algorithms: `rsa`, `ecdsa-p224`, `ecdsa-p256`, `ecdsa-p384`, `ecdsa-p521`,
`ed25519`, `ml-dsa-44`, `ml-dsa-65`, `ml-dsa-87`.

Signature algorithms: `rsa-pkcs1-sha1`, `rsa-pkcs1-sha256`,
`rsa-pkcs1-sha384`, `rsa-pkcs1-sha512`, `rsa-pss-sha256`, `rsa-pss-sha384`,
`rsa-pss-sha512`, `ecdsa-sha1`, `ecdsa-sha256`, `ecdsa-sha384`,
`ecdsa-sha512`, `ed25519`, `ml-dsa-44`, `ml-dsa-65`, `ml-dsa-87`.

MD2, MD5 and DSA are not supported, so they can never be allowed.

The file [`recommended-settings.yml`](recommended-settings.yml) contains a
recommended baseline that you can use as a starting point.

Example:

```yaml
allowedKeyAlgorithms:
  - rsa
  - ecdsa-p384
minimumRsaKeySize: 3072
allowedSignatureAlgorithms:
  - rsa-pss-sha384
  - ecdsa-sha384
```

## Recommended policy configuration

The policy evaluates all the Secrets, but only TLS Secrets are inspected. To
avoid starting the policy for other Secrets, use a `matchConditions` filter in
the policy:

```yaml
apiVersion: policies.kubewarden.io/v1
kind: ClusterAdmissionPolicy
metadata:
  name: tls-secret-policy
spec:
  module: ghcr.io/kubewarden/policies/tls-secret-policy:latest
  mutating: false
  rules:
    - apiGroups: [""]
      apiVersions: ["v1"]
      resources: ["secrets"]
      operations: ["CREATE", "UPDATE"]
  matchConditions:
    - name: only-tls-secrets
      expression: "object.type == 'kubernetes.io/tls'"
  settings:
    allowedKeyAlgorithms:
      - ecdsa-p384
    allowedSignatureAlgorithms:
      - ecdsa-sha384
```

## Background audit

The policy can be used by the Audit Scanner to find existing non-compliant
Secrets. The Audit Scanner needs permission to read Secrets, which is not
granted by default.
