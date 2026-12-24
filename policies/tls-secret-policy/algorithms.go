package main

import (
	"crypto/ecdsa"
	"crypto/mldsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"
)

const (
	keyAlgorithmDSA        = "dsa"
	unknownAlgorithmFormat = "unknown (OID %s)"
	unknownAlgorithm       = "unknown"
)

//nolint:gochecknoglobals // read-only lookup table.
var signatureAlgorithmNames = map[x509.SignatureAlgorithm]string{
	x509.UnknownSignatureAlgorithm: unknownAlgorithm,
	x509.MD2WithRSA:                "rsa-pkcs1-md2",
	x509.MD5WithRSA:                "rsa-pkcs1-md5",
	x509.SHA1WithRSA:               "rsa-pkcs1-sha1",
	x509.SHA256WithRSA:             "rsa-pkcs1-sha256",
	x509.SHA384WithRSA:             "rsa-pkcs1-sha384",
	x509.SHA512WithRSA:             "rsa-pkcs1-sha512",
	x509.DSAWithSHA1:               "dsa-sha1",
	x509.DSAWithSHA256:             "dsa-sha256",
	x509.ECDSAWithSHA1:             "ecdsa-sha1",
	x509.ECDSAWithSHA256:           "ecdsa-sha256",
	x509.ECDSAWithSHA384:           "ecdsa-sha384",
	x509.ECDSAWithSHA512:           "ecdsa-sha512",
	x509.SHA256WithRSAPSS:          "rsa-pss-sha256",
	x509.SHA384WithRSAPSS:          "rsa-pss-sha384",
	x509.SHA512WithRSAPSS:          "rsa-pss-sha512",
	x509.PureEd25519:               algorithmEd25519,
	x509.MLDSA44:                   algorithmMLDSA44,
	x509.MLDSA65:                   algorithmMLDSA65,
	x509.MLDSA87:                   algorithmMLDSA87,
}

// keyAlgorithm returns the name, as used in the settings, of the algorithm of
// the public key of the certificate. Algorithms that cannot be identified, or
// that can never be allowed, get a name that is never accepted by the settings.
func keyAlgorithm(certificate *x509.Certificate) string {
	switch certificate.PublicKeyAlgorithm {
	case x509.RSA:
		return keyAlgorithmRSA
	case x509.ECDSA:
		return ecdsaKeyAlgorithm(certificate)
	case x509.Ed25519:
		return algorithmEd25519
	case x509.MLDSA:
		return mldsaKeyAlgorithm(certificate)
	case x509.DSA:
		return keyAlgorithmDSA
	case x509.UnknownPublicKeyAlgorithm:
	}

	return unknownKeyAlgorithm(certificate)
}

func ecdsaKeyAlgorithm(certificate *x509.Certificate) string {
	publicKey, ok := certificate.PublicKey.(*ecdsa.PublicKey)
	if ok {
		switch publicKey.Curve.Params().Name {
		case "P-224":
			return "ecdsa-p224"
		case "P-256":
			return "ecdsa-p256"
		case "P-384":
			return "ecdsa-p384"
		case "P-521":
			return "ecdsa-p521"
		}
	}

	return unknownKeyAlgorithm(certificate)
}

func mldsaKeyAlgorithm(certificate *x509.Certificate) string {
	publicKey, ok := certificate.PublicKey.(*mldsa.PublicKey)
	if ok {
		switch publicKey.Parameters() {
		case mldsa.MLDSA44():
			return algorithmMLDSA44
		case mldsa.MLDSA65():
			return algorithmMLDSA65
		case mldsa.MLDSA87():
			return algorithmMLDSA87
		}
	}

	return unknownKeyAlgorithm(certificate)
}

// signatureAlgorithm returns the name, as used in the settings, of the
// algorithm used to sign the certificate. Algorithms that cannot be
// identified, or that can never be allowed, get a name that is never accepted
// by the settings.
func signatureAlgorithm(certificate *x509.Certificate) string {
	name, ok := signatureAlgorithmNames[certificate.SignatureAlgorithm]
	if ok && name != unknownAlgorithm {
		return name
	}

	var parsed struct {
		TBSCertificate     asn1.RawValue
		SignatureAlgorithm pkix.AlgorithmIdentifier
		SignatureValue     asn1.BitString
	}

	_, err := asn1.Unmarshal(certificate.Raw, &parsed)
	if err != nil {
		return unknownAlgorithm
	}

	return fmt.Sprintf(unknownAlgorithmFormat, parsed.SignatureAlgorithm.Algorithm)
}

func unknownKeyAlgorithm(certificate *x509.Certificate) string {
	var parsed struct {
		Algorithm pkix.AlgorithmIdentifier
		PublicKey asn1.BitString
	}

	_, err := asn1.Unmarshal(certificate.RawSubjectPublicKeyInfo, &parsed)
	if err != nil {
		return unknownAlgorithm
	}

	return fmt.Sprintf(unknownAlgorithmFormat, parsed.Algorithm.Algorithm)
}
