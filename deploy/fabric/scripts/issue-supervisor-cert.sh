#!/bin/sh
set -eu

CA_NAME="${CA_NAME:-ca-org1}"
CA_ADMIN_USER="${FABRIC_CA_ADMIN_USER:-admin}"
CA_ADMIN_PASS="${FABRIC_CA_ADMIN_PASS:-adminpw}"
ENROLL_ID="${SUPERVISOR_ENROLL_ID:-supervisor}"
ENROLL_SECRET="${SUPERVISOR_ENROLL_SECRET:-supervisorpw}"
USER_DIR_NAME="${SUPERVISOR_USER_DIR:-Supervisor@org1.example.com}"
TLS_CERT="/etc/hyperledger/fabric-ca-server/tls-cert.pem"
ROOT_CA_CERT="/etc/hyperledger/fabric-ca-server-config/ca.org1.example.com-cert.pem"
CLIENT_HOME="/etc/hyperledger/fabric-ca-server/client-home"
ADMIN_MSP="${CLIENT_HOME}/admin-msp"
OUT_MSP="/etc/hyperledger/fabric-ca-server/issued/${USER_DIR_NAME}/msp"

export FABRIC_CA_CLIENT_HOME="${CLIENT_HOME}"
mkdir -p "${CLIENT_HOME}"

echo ">>> [1/4] Enrolling CA bootstrap admin..."
fabric-ca-client enroll \
  -u "https://${CA_ADMIN_USER}:${CA_ADMIN_PASS}@127.0.0.1:7054" \
  --caname "${CA_NAME}" \
  --tls.certfiles "${TLS_CERT}" \
  -M "${ADMIN_MSP}"

echo ">>> [2/4] Registering ${ENROLL_ID} with ABAC attribute role=supervisor:ecert..."
if ! fabric-ca-client register \
  --caname "${CA_NAME}" \
  --id.name "${ENROLL_ID}" \
  --id.secret "${ENROLL_SECRET}" \
  --id.type client \
  --id.affiliation "" \
  --id.attrs 'role=supervisor:ecert' \
  --tls.certfiles "${TLS_CERT}" \
  -M "${ADMIN_MSP}" 2>/tmp/reg.err; then
  if grep -qi "already registered" /tmp/reg.err; then
    echo ">>> Identity ${ENROLL_ID} already registered; enforcing type=client, secret, and role=supervisor:ecert..."
    fabric-ca-client identity modify "${ENROLL_ID}" \
      --caname "${CA_NAME}" \
      --secret "${ENROLL_SECRET}" \
      --type client \
      --attrs 'role=supervisor:ecert' \
      --tls.certfiles "${TLS_CERT}" \
      -M "${ADMIN_MSP}"
  else
    cat /tmp/reg.err >&2
    exit 1
  fi
fi

echo ">>> [3/4] Enrolling ${ENROLL_ID} to issue X.509 certificate with Fabric OID 1.2.3.4.5.6.7.8.1..."
rm -rf "${OUT_MSP}"
mkdir -p "${OUT_MSP}"
fabric-ca-client enroll \
  -u "https://${ENROLL_ID}:${ENROLL_SECRET}@127.0.0.1:7054" \
  --caname "${CA_NAME}" \
  --enrollment.attrs "role" \
  --tls.certfiles "${TLS_CERT}" \
  -M "${OUT_MSP}"

echo ">>> [4/4] Normalizing MSP layout to match Org1MSP NodeOUs..."
if [ -f "${OUT_MSP}/signcerts/cert.pem" ]; then
  mv "${OUT_MSP}/signcerts/cert.pem" "${OUT_MSP}/signcerts/${USER_DIR_NAME}-cert.pem"
fi

rm -rf "${OUT_MSP}/cacerts"
mkdir -p "${OUT_MSP}/cacerts"
cp "${ROOT_CA_CERT}" "${OUT_MSP}/cacerts/ca.org1.example.com-cert.pem"

KEY_FILE=$(ls "${OUT_MSP}/keystore/"*_sk 2>/dev/null | head -n 1 || true)
if [ -n "${KEY_FILE}" ] && [ "${KEY_FILE}" != "${OUT_MSP}/keystore/priv_sk" ]; then
  mv "${KEY_FILE}" "${OUT_MSP}/keystore/priv_sk"
fi

cat > "${OUT_MSP}/config.yaml" <<'EOF'
NodeOUs:
  Enable: true
  ClientOUIdentifier:
    Certificate: cacerts/ca.org1.example.com-cert.pem
    OrganizationalUnitIdentifier: client
  PeerOUIdentifier:
    Certificate: cacerts/ca.org1.example.com-cert.pem
    OrganizationalUnitIdentifier: peer
  AdminOUIdentifier:
    Certificate: cacerts/ca.org1.example.com-cert.pem
    OrganizationalUnitIdentifier: admin
  OrdererOUIdentifier:
    Certificate: cacerts/ca.org1.example.com-cert.pem
    OrganizationalUnitIdentifier: orderer
EOF

echo ">>> Successfully issued ${USER_DIR_NAME} MSP at ${OUT_MSP}"
