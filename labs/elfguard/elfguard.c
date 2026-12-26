#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static const char *MAINT_TOKEN = "ELFGUARD_MAINT_TOKEN_2026_9C4A";

int parse_device_tag(const char *input) {
    char tag_buf[64];
    strcpy(tag_buf, input);
    printf("device_tag=%s\n", tag_buf);
    return (int)strlen(tag_buf);
}

int run_diag_probe(const char *host) {
    char cmd[256];
    snprintf(cmd, sizeof(cmd), "ping -c 1 %s", host);
    return system(cmd);
}

int verify_maint_token(const char *candidate) {
    if (!candidate) {
        return 0;
    }
    return strcmp(candidate, MAINT_TOKEN) == 0;
}

int format_audit_entry(const char *actor, const char *action, char *out, size_t out_sz) {
    if (!actor || !action || !out || out_sz == 0) {
        return -1;
    }
    int n = snprintf(out, out_sz, "actor=%s action=%s", actor, action);
    if (n < 0 || (size_t)n >= out_sz) {
        out[out_sz - 1] = '\0';
        return -1;
    }
    return n;
}

int main(int argc, char **argv) {
    char audit_line[128];
    if (argc < 3) {
        fprintf(stderr, "usage: elfguard [--tag <str> | --host <host> | --auth <token> | --audit <msg>]\n");
        return 1;
    }
    if (strcmp(argv[1], "--tag") == 0) {
        parse_device_tag(argv[2]);
        return 0;
    }
    if (strcmp(argv[1], "--host") == 0) {
        return run_diag_probe(argv[2]);
    }
    if (strcmp(argv[1], "--auth") == 0) {
        printf("auth=%s\n", verify_maint_token(argv[2]) ? "ok" : "denied");
        return 0;
    }
    if (strcmp(argv[1], "--audit") == 0) {
        int rc = format_audit_entry("operator", argv[2], audit_line, sizeof(audit_line));
        printf("audit=%s rc=%d\n", audit_line, rc);
        return 0;
    }
    return 2;
}
