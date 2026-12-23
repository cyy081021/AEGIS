<?php
if (!defined('ABSPATH')) {
    exit;
}

/**
 * Centralized REST pre-dispatch enforcement for the /acme-audit/v1/ namespace.
 * Blocks anonymous and non-administrator accounts before route handlers execute.
 */
function acme_audit_enforce_gateway_policy($result, WP_REST_Server $server, WP_REST_Request $request) {
    $route = (string) $request->get_route();
    $normalized = preg_replace('#/+#', '/', '/' . ltrim(strtolower(rawurldecode($route)), '/'));
    $isHardened = strpos($normalized, '/acme-audit/v1/hardened-health') === 0;
    $isLegacyDiag = strpos($route, '/acme-audit/v1/diagnostics') === 0;
    if (!$isHardened && !$isLegacyDiag) {
        return $result;
    }
    if (!is_user_logged_in()) {
        return new WP_Error(
            'acme_gateway_unauthenticated',
            'Authentication required for audit gateway.',
            ['status' => 401]
        );
    }
    if (!current_user_can('manage_options')) {
        return new WP_Error(
            'acme_gateway_forbidden',
            'Administrator capability required for audit gateway.',
            ['status' => 403]
        );
    }
    return $result;
}

add_filter('rest_pre_dispatch', 'acme_audit_enforce_gateway_policy', 10, 3);
