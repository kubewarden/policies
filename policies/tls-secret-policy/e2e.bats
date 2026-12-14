#!/usr/bin/env bats

@test "accept a Secret that is not a TLS Secret" {
  run kwctl run annotated-policy.wasm \
    -r test_data/secret-opaque.json \
    --settings-path recommended-settings.yml

  # this prints the output when one the checks below fails
  echo "output = ${output}"

  [ "$status" -eq 0 ]
  [ $(expr "$output" : '.*"allowed":true.*') -ne 0 ]
}

@test "accept a TLS Secret with a leaf certificate followed by an intermediate" {
  run kwctl run annotated-policy.wasm \
    -r test_data/secret-tls-valid.json \
    --settings-path recommended-settings.yml

  echo "output = ${output}"

  [ "$status" -eq 0 ]
  [ $(expr "$output" : '.*"allowed":true.*') -ne 0 ]
}

@test "reject a TLS Secret with a malformed certificate" {
  run kwctl run annotated-policy.wasm \
    -r test_data/secret-tls-malformed.json \
    --settings-path recommended-settings.yml

  echo "output = ${output}"

  [ "$status" -eq 0 ]
  [ $(expr "$output" : '.*"allowed":false.*') -ne 0 ]
  [ $(expr "$output" : '.*tls.crt: cannot find a PEM block.*') -ne 0 ]
}

@test "reject a TLS Secret whose key and signature algorithms are not allowed" {
  run kwctl run annotated-policy.wasm \
    -r test_data/secret-tls-valid.json \
    --settings-path test_data/settings-strict.yml

  echo "output = ${output}"

  [ "$status" -eq 0 ]
  [ $(expr "$output" : '.*"allowed":false.*') -ne 0 ]
  [ $(expr "$output" : '.*tls.crt: key algorithm ecdsa-p384 is not allowed, allowed key algorithms are: ecdsa-p521.*') -ne 0 ]
  [ $(expr "$output" : '.*tls.crt: signature algorithm ecdsa-sha384 is not allowed, allowed signature algorithms are: ecdsa-sha512.*') -ne 0 ]
}

@test "check only the key algorithm when allowedSignatureAlgorithms is missing" {
  run kwctl run annotated-policy.wasm \
    -r test_data/secret-tls-valid.json \
    --settings-path test_data/settings-keys-only.yml

  echo "output = ${output}"

  [ "$status" -eq 0 ]
  [ $(expr "$output" : '.*"allowed":false.*') -ne 0 ]
  [ $(expr "$output" : '.*tls.crt: key algorithm ecdsa-p384 is not allowed.*') -ne 0 ]
  [ $(expr "$output" : '.*signature algorithm.*') -eq 0 ]
}

@test "reject a TLS Secret with an RSA key smaller than the minimum" {
  run kwctl run annotated-policy.wasm \
    -r test_data/secret-tls-rsa2048.json \
    --settings-path test_data/settings-rsa-3072.yml

  echo "output = ${output}"

  [ "$status" -eq 0 ]
  [ $(expr "$output" : '.*"allowed":false.*') -ne 0 ]
  [ $(expr "$output" : '.*tls.crt: RSA key size is 2048 bits, the minimum is 3072 bits.*') -ne 0 ]
}

@test "accept a TLS Secret with an RSA key of the minimum size" {
  run kwctl run annotated-policy.wasm \
    -r test_data/secret-tls-rsa2048.json \
    --settings-path test_data/settings-rsa-2048.yml

  echo "output = ${output}"

  [ "$status" -eq 0 ]
  [ $(expr "$output" : '.*"allowed":true.*') -ne 0 ]
}

@test "reject settings without any allowed algorithm" {
  run kwctl run annotated-policy.wasm \
    -r test_data/secret-tls-valid.json \
    --settings-json '{}'

  echo "output = ${output}"

  [ "$status" -ne 0 ]
  [ $(expr "$output" : '.*allowedKeyAlgorithms must contain at least one algorithm.*') -ne 0 ]
}

@test "reject RSA keys allowed without a minimum size" {
  run kwctl run annotated-policy.wasm \
    -r test_data/secret-tls-valid.json \
    --settings-path test_data/settings-invalid.yml

  echo "output = ${output}"

  [ "$status" -ne 0 ]
  [ $(expr "$output" : '.*minimumRsaKeySize must be greater than 0.*') -ne 0 ]
}
