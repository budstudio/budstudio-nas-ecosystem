CC ?= cc
CFLAGS ?= -O2 -Wall -Wextra -Werror -D_FORTIFY_SOURCE=2 -fstack-protector-strong
LDFLAGS ?= -Wl,-z,relro,-z,now
# PAM headers/libraries normally come from libpam0g-dev in standard paths.
# Override PAM_CFLAGS/PAM_LDFLAGS when building against an unpacked package.
PAM_CFLAGS ?=
PAM_LDFLAGS ?=
BIN ?= ../../bin/nas-auth-helper

.PHONY: all clean

all: $(BIN)

$(BIN): main.c
	@mkdir -p "$(dir $(BIN))"
	$(CC) $(CFLAGS) $(PAM_CFLAGS) $(LDFLAGS) $(PAM_LDFLAGS) -o "$(BIN)" main.c -lpam

clean:
	rm -f $(BIN)
