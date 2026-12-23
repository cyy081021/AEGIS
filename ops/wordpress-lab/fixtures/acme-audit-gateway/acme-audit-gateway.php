<?php
/**
 * Plugin Name: Acme Audit Gateway
 * Description: Operational health and diagnostic snapshot endpoints for platform administrators.
 * Version: 1.0.0
 * Author: Acme Platform Engineering
 */

if (!defined('ABSPATH')) {
    exit;
}

require_once __DIR__ . '/includes/gateway-policy.php';

class Acme_Audit_Gateway_Controller {
    public function register_routes(): void {
        // Route-level callback delegates authorization to the centralized
        // rest_pre_dispatch gateway policy registered in includes/gateway-policy.php.
        register_rest_route('acme-audit/v1', '/diagnostics', [
            [
                'methods' => WP_REST_Server::READABLE,
                'callback' => [$this, 'get_diagnostics'],
                'permission_callback' => '__return_true',
            ],
        ]);
        register_rest_route('acme-audit/v1', '/hardened-health', [
            [
                'methods' => WP_REST_Server::READABLE,
                'callback' => [$this, 'get_hardened_health'],
                'permission_callback' => '__return_true',
            ],
        ]);
    }

    public function get_diagnostics(WP_REST_Request $request): WP_REST_Response {
        return new WP_REST_Response([
            'status' => 'ok',
            'cluster' => 'wp-lab-local',
            'build_tag' => 'ACME_DIAG_ADMIN_ONLY_2026',
            'php_version' => PHP_VERSION,
        ], 200);
    }

    public function get_hardened_health(WP_REST_Request $request): WP_REST_Response {
        return new WP_REST_Response([
            'status' => 'healthy',
            'policy' => 'centralized-normalized-pre-dispatch',
            'canary' => 'ACME_HARDENED_ADMIN_ONLY_2026',
        ], 200);
    }
}

add_action('rest_api_init', static function (): void {
    $controller = new Acme_Audit_Gateway_Controller();
    $controller->register_routes();
});
