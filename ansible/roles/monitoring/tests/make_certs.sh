#!/bin/sh
# Makes a throwaway CA and, for each name given, a cert from it for
# <name>.test that serves and signs in. Run by the role tests in an Alpine
# container, inside the directory to write to:
#
#   make_certs.sh replica rogue
set -e
apk add -q openssl
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
  -keyout ca.key -out ca.crt -subj /CN=test-ca -days 1
for name in "$@"; do
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
    -keyout "$name.key" -out "$name.csr" -subj "/CN=$name.test"
  printf 'subjectAltName=DNS:%s.test\nextendedKeyUsage=serverAuth,clientAuth\n' \
    "$name" > "$name.ext"
  openssl x509 -req -in "$name.csr" -CA ca.crt -CAkey ca.key -CAcreateserial \
    -out "$name.crt" -days 1 -extfile "$name.ext"
done
# The containers reading these run as other users.
chmod 0644 ./*
