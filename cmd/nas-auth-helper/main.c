/*
 * nas-auth-helper - minimal socket-activated PAM helper.
 *
 * Reads one HTTP/1.1 POST /authenticate request per connection with a JSON
 * body {"username":"...","password":"..."} and replies 200 or 401. The only
 * privileged process in the stack: it calls libpam with PAM_SERVICE=relieve
 * so pam_faillock and the OMV stack keep working.
 *
 * Build: make -C cmd/nas-auth-helper
 */
#define _GNU_SOURCE
#include <ctype.h>
#include <errno.h>
#include <fcntl.h>
#include <pwd.h>
#include <signal.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <sys/un.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

#include <security/pam_appl.h>

#define SERVICE "relieve"
#define DEFAULT_SOCKET "/run/nas-auth/auth.sock"
#define MAX_REQUEST 16384
#define MAX_BODY 4096
#define MAX_FIELD 1024

struct pam_credentials {
    const char *username;
    const char *password;
};

static int conversation(int num_msg, const struct pam_message **msg,
                        struct pam_response **resp, void *appdata_ptr)
{
    struct pam_credentials *creds = (struct pam_credentials *)appdata_ptr;
    if (num_msg <= 0 || num_msg > 8 || creds == NULL)
        return PAM_CONV_ERR;
    struct pam_response *out = calloc((size_t)num_msg, sizeof(*out));
    if (out == NULL)
        return PAM_BUF_ERR;
    for (int i = 0; i < num_msg; i++) {
        const char *text = NULL;
        switch (msg[i]->msg_style) {
        case PAM_PROMPT_ECHO_OFF:
            text = creds->password;
            break;
        case PAM_PROMPT_ECHO_ON:
            text = creds->username;
            break;
        case PAM_ERROR_MSG:
        case PAM_TEXT_INFO:
            continue;
        default:
            free(out);
            return PAM_CONV_ERR;
        }
        out[i].resp = strdup(text ? text : "");
        if (out[i].resp == NULL) {
            for (int j = 0; j < i; j++)
                free(out[j].resp);
            free(out);
            return PAM_BUF_ERR;
        }
    }
    *resp = out;
    return PAM_SUCCESS;
}

static void json_unescape(const char *src, size_t len, char *dst, size_t cap)
{
    size_t o = 0;
    for (size_t i = 0; i < len && o + 1 < cap; i++) {
        char c = src[i];
        if (c == '\\' && i + 1 < len) {
            char n = src[i + 1];
            switch (n) {
            case 'n': dst[o++] = '\n'; i++; continue;
            case 't': dst[o++] = '\t'; i++; continue;
            case 'r': dst[o++] = '\r'; i++; continue;
            case '"': dst[o++] = '"'; i++; continue;
            case '\\': dst[o++] = '\\'; i++; continue;
            case '/': dst[o++] = '/'; i++; continue;
            case 'u': {
                /* Minimal \uXXXX: accept only ASCII range. */
                if (i + 5 < len) {
                    char hex[5] = {src[i + 2], src[i + 3], src[i + 4], src[i + 5], 0};
                    char *end = NULL;
                    long v = strtol(hex, &end, 16);
                    if (end && *end == 0 && v > 0 && v < 0x80) {
                        dst[o++] = (char)v;
                        i += 5;
                        continue;
                    }
                }
                dst[o++] = '?';
                i += 1;
                continue;
            }
            default:
                dst[o++] = n;
                i++;
                continue;
            }
        }
        dst[o++] = c;
    }
    dst[o] = 0;
}

/* Extract a JSON string field. Returns 0 on success, -1 when absent. */
static int json_field(const char *json, const char *key, char *out, size_t cap)
{
    char pattern[64];
    snprintf(pattern, sizeof(pattern), "\"%s\"", key);
    const char *p = strstr(json, pattern);
    if (p == NULL)
        return -1;
    p += strlen(pattern);
    while (*p && isspace((unsigned char)*p))
        p++;
    if (*p != ':')
        return -1;
    p++;
    while (*p && isspace((unsigned char)*p))
        p++;
    if (*p != '"')
        return -1;
    p++;
    const char *end = p;
    while (*end && *end != '"') {
        if (*end == '\\' && *(end + 1))
            end++;
        end++;
    }
    if (*end != '"')
        return -1;
    json_unescape(p, (size_t)(end - p), out, cap);
    return 0;
}

static int read_request(int fd, char *buf, size_t cap, size_t *body_at, size_t *body_len)
{
    size_t used = 0;
    ssize_t n;
    char *header_end = NULL;
    while (used + 1 < cap) {
        n = recv(fd, buf + used, cap - used - 1, 0);
        if (n <= 0)
            return -1;
        used += (size_t)n;
        buf[used] = 0;
        header_end = strstr(buf, "\r\n\r\n");
        if (header_end != NULL)
            break;
    }
    if (header_end == NULL)
        return -1;
    *body_at = (size_t)(header_end - buf) + 4;
    *body_len = 0;

    if (strncmp(buf, "POST /authenticate", 18) != 0)
        return -1;

    long content_length = 0;
    const char *cl = strcasestr(buf, "content-length:");
    if (cl != NULL) {
        content_length = strtol(cl + 15, NULL, 10);
        if (content_length < 0 || content_length > MAX_BODY)
            return -1;
    }
    while ((size_t)content_length > used - *body_at) {
        n = recv(fd, buf + used, cap - used - 1, 0);
        if (n <= 0)
            return -1;
        used += (size_t)n;
    }
    *body_len = (size_t)content_length;
    return 0;
}

static void reply(int fd, int code, const char *json)
{
    char body[128];
    if (json == NULL)
        json = code == 200 ? "{\"ok\":true}" : "{\"ok\":false}";
    snprintf(body, sizeof(body), "%s", json);
    char head[256];
    int head_len = snprintf(head, sizeof(head),
                            "HTTP/1.1 %d %s\r\n"
                            "Content-Type: application/json\r\n"
                            "Content-Length: %zu\r\n"
                            "Connection: close\r\n\r\n",
                            code, code == 200 ? "OK" : "Unauthorized", strlen(body));
    (void)send(fd, head, (size_t)head_len, MSG_NOSIGNAL);
    (void)send(fd, body, strlen(body), MSG_NOSIGNAL);
}

static int authenticate(const char *username, const char *password)
{
    struct pam_credentials creds = {username, password};
    struct pam_conv conv = {conversation, &creds};
    pam_handle_t *pamh = NULL;
    int rc = pam_start(SERVICE, username, &conv, &pamh);
    if (rc != PAM_SUCCESS)
        return -1;
    rc = pam_authenticate(pamh, PAM_DISALLOW_NULL_AUTHTOK);
    pam_end(pamh, rc);
    return rc == PAM_SUCCESS ? 0 : -1;
}

static void handle_connection(int fd)
{
    char *buf = malloc(MAX_REQUEST);
    if (buf == NULL) {
        reply(fd, 500, NULL);
        return;
    }
    size_t body_at = 0, body_len = 0;
    if (read_request(fd, buf, MAX_REQUEST, &body_at, &body_len) != 0) {
        reply(fd, 400, "{\"error\":\"bad request\"}");
        free(buf);
        return;
    }
    char *body = buf + body_at;
    body[body_len] = 0;

    char user[MAX_FIELD];
    char pass[MAX_FIELD];
    if (json_field(body, "username", user, sizeof(user)) != 0 ||
        json_field(body, "password", pass, sizeof(pass)) != 0 ||
        user[0] == 0 || pass[0] == 0) {
        reply(fd, 401, "{\"ok\":false}");
        free(buf);
        return;
    }
    memset(body, 0, body_len);
    if (authenticate(user, pass) == 0)
        reply(fd, 200, NULL);
    else
        reply(fd, 401, "{\"ok\":false}");
    memset(pass, 0, sizeof(pass));
    free(buf);
}

static int listen_socket(const char *path)
{
    int fd = -1;
    int fds = -1;
    const char *listen_fds = getenv("LISTEN_FDS");
    const char *listen_pid = getenv("LISTEN_PID");
    if (listen_fds != NULL && listen_pid != NULL) {
        long pid = strtol(listen_pid, NULL, 10);
        long count = strtol(listen_fds, NULL, 10);
        if (pid == (long)getpid() && count >= 1) {
            fd = 3;
            (void)fcntl(fd, F_SETFD, FD_CLOEXEC);
            return fd;
        }
    }
    fd = socket(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0);
    if (fd < 0)
        return -1;
    struct sockaddr_un addr;
    memset(&addr, 0, sizeof(addr));
    addr.sun_family = AF_UNIX;
    if (strlen(path) >= sizeof(addr.sun_path)) {
        close(fd);
        return -1;
    }
    strncpy(addr.sun_path, path, sizeof(addr.sun_path) - 1);
    (void)unlink(path);
    if (bind(fd, (struct sockaddr *)&addr, sizeof(addr)) != 0) {
        close(fd);
        return -1;
    }
    (void)chmod(path, 0660);
    if (listen(fd, 16) != 0) {
        close(fd);
        return -1;
    }
    (void)fds;
    return fd;
}

int main(int argc, char **argv)
{
    const char *socket_path = argc > 1 ? argv[1] : DEFAULT_SOCKET;
    signal(SIGCHLD, SIG_IGN);
    signal(SIGPIPE, SIG_IGN);

    int fd = listen_socket(socket_path);
    if (fd < 0) {
        fprintf(stderr, "nas-auth-helper: cannot listen on %s: %s\n", socket_path, strerror(errno));
        return 1;
    }
    fprintf(stderr, "nas-auth-helper: listening on %s (PAM service %s)\n", socket_path, SERVICE);

    for (;;) {
        int conn = accept4(fd, NULL, NULL, SOCK_CLOEXEC);
        if (conn < 0) {
            if (errno == EINTR)
                continue;
            fprintf(stderr, "nas-auth-helper: accept failed: %s\n", strerror(errno));
            usleep(100000);
            continue;
        }
        struct timeval tv = {10, 0};
        (void)setsockopt(conn, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
        (void)setsockopt(conn, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));
        pid_t pid = fork();
        if (pid == 0) {
            close(fd);
            handle_connection(conn);
            close(conn);
            _exit(0);
        }
        close(conn);
        while (waitpid(-1, NULL, WNOHANG) > 0) {
        }
    }
}
