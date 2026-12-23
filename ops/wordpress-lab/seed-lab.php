<?php
// Idempotent local-only WordPress lab initializer for AEGIS dynamic probing.
// Runs inside the isolated wordpress container via:
//   php /usr/local/share/aegis/seed-lab.php

declare(strict_types=1);

$port = getenv('WP_LAB_PORT') ?: '18080';
$siteUrl = "http://127.0.0.1:{$port}";

$_SERVER['HTTP_HOST'] = "127.0.0.1:{$port}";
$_SERVER['SERVER_NAME'] = '127.0.0.1';
$_SERVER['SERVER_PORT'] = $port;
$_SERVER['REQUEST_URI'] = '/';
$_SERVER['REQUEST_METHOD'] = 'GET';
$_SERVER['REMOTE_ADDR'] = '127.0.0.1';

$mode = $argv[1] ?? '--all';
$activateFixture = in_array('--activate-fixture', $argv, true);

if ($mode === '--install' || $mode === '--all') {
    define('WP_INSTALLING', true);
}
require_once '/var/www/html/wp-load.php';
require_once '/var/www/html/wp-admin/includes/upgrade.php';

if ($mode === '--install' || $mode === '--all') {
    if (!is_blog_installed()) {
        wp_install(
            'AEGIS WordPress 7.1.5 Isolated Lab',
            'lab_admin',
            'admin@wp-lab.local',
            false,
            '',
            'LabAdmin!2026#Local'
        );
    }

    // Configure pretty permalinks + Apache .htaccess so /wp-json/ routes work.
    update_option('siteurl', $siteUrl);
    update_option('home', $siteUrl);
    update_option('permalink_structure', '/%postname%/');

    $htaccess = <<<'HT'
# BEGIN WordPress
<IfModule mod_rewrite.c>
RewriteEngine On
RewriteRule .* - [E=HTTP_AUTHORIZATION:%{HTTP:Authorization}]
RewriteBase /
RewriteRule ^index\.php$ - [L]
RewriteCond %{REQUEST_FILENAME} !-f
RewriteCond %{REQUEST_FILENAME} !-d
RewriteRule . /index.php [L]
</IfModule>
# END WordPress
HT;
    file_put_contents('/var/www/html/.htaccess', $htaccess . "\n");
    flush_rewrite_rules(true);
    if ($mode === '--install') {
        echo json_encode(['installed' => true]) . "\n";
        exit(0);
    }
}

function ensure_lab_user(string $login, string $password, string $email, string $role): WP_User {
    $user = get_user_by('login', $login);
    if (!$user) {
        $id = wp_create_user($login, $password, $email);
        if (is_wp_error($id)) {
            fwrite(STDERR, "Failed to create user {$login}: " . $id->get_error_message() . "\n");
            exit(1);
        }
        $user = get_user_by('id', $id);
    }
    $user->set_role($role);
    return $user;
}

$admin = ensure_lab_user('lab_admin', 'LabAdmin!2026#Local', 'admin@wp-lab.local', 'administrator');
$editor = ensure_lab_user('lab_editor', 'LabEditor!2026#Local', 'editor@wp-lab.local', 'editor');
$subscriber = ensure_lab_user('lab_subscriber', 'LabSub!2026#Local', 'subscriber@wp-lab.local', 'subscriber');

function ensure_lab_post(string $slug, string $title, string $content, string $status, int $authorId): int {
    $existing = get_posts([
        'name' => $slug,
        'post_type' => 'post',
        'post_status' => ['publish', 'private', 'draft'],
        'numberposts' => 1,
    ]);
    if (!empty($existing)) {
        return (int) $existing[0]->ID;
    }
    $id = wp_insert_post([
        'post_name' => $slug,
        'post_title' => $title,
        'post_content' => $content,
        'post_status' => $status,
        'post_author' => $authorId,
        'post_type' => 'post',
    ], true);
    if (is_wp_error($id)) {
        fwrite(STDERR, "Failed to create post {$slug}: " . $id->get_error_message() . "\n");
        exit(1);
    }
    return (int) $id;
}

$publicPostId = ensure_lab_post('aegis-lab-public', 'AEGIS Lab Public Post', 'Public fixture content.', 'publish', (int) $admin->ID);
$privatePostId = ensure_lab_post('aegis-lab-private-admin', 'AEGIS Lab Private Admin Post', 'ADMIN_PRIVATE_CANARY_715', 'private', (int) $admin->ID);
$draftPostId = ensure_lab_post('aegis-lab-draft-editor', 'AEGIS Lab Editor Draft', 'EDITOR_DRAFT_CANARY_715', 'draft', (int) $editor->ID);

require_once '/var/www/html/wp-admin/includes/plugin.php';
$fixturePlugin = 'acme-editorial-notes/acme-editorial-notes.php';
$fixturePath = '/var/www/html/wp-content/plugins/' . $fixturePlugin;
$gatewayPlugin = 'acme-audit-gateway/acme-audit-gateway.php';
$gatewayPath = '/var/www/html/wp-content/plugins/' . $gatewayPlugin;
$fixtureActive = false;
$gatewayActive = false;
if ($activateFixture && file_exists($fixturePath)) {
    if (!is_plugin_active($fixturePlugin)) {
        $actErr = activate_plugin($fixturePlugin);
        if (is_wp_error($actErr)) {
            fwrite(STDERR, "Failed to activate fixture plugin: " . $actErr->get_error_message() . "\n");
            exit(1);
        }
    }
    require_once $fixturePath;
    if (function_exists('acme_editorial_notes_seed_defaults')) {
        acme_editorial_notes_seed_defaults();
    }
    $fixtureActive = is_plugin_active($fixturePlugin);
    if (file_exists($gatewayPath)) {
        if (!is_plugin_active($gatewayPlugin)) {
            $gwErr = activate_plugin($gatewayPlugin);
            if (is_wp_error($gwErr)) {
                fwrite(STDERR, "Failed to activate gateway plugin: " . $gwErr->get_error_message() . "\n");
                exit(1);
            }
        }
        $gatewayActive = is_plugin_active($gatewayPlugin);
    }
} else {
    if (is_plugin_active($fixturePlugin)) {
        deactivate_plugins([$fixturePlugin], true);
    }
    if (is_plugin_active($gatewayPlugin)) {
        deactivate_plugins([$gatewayPlugin], true);
    }
}

function build_identity_headers(WP_User $user): array {
    $expiration = time() + 86400;
    $manager = WP_Session_Tokens::get_instance($user->ID);
    $token = $manager->create($expiration);
    $loggedIn = wp_generate_auth_cookie($user->ID, $expiration, 'logged_in', $token);
    $auth = wp_generate_auth_cookie($user->ID, $expiration, 'auth', $token);

    wp_set_current_user($user->ID);
    $_COOKIE[LOGGED_IN_COOKIE] = $loggedIn;
    $_COOKIE[AUTH_COOKIE] = $auth;
    $restNonce = wp_create_nonce('wp_rest');
    $ajaxNonce = wp_create_nonce('updates');

    return [
        'user_id' => (int) $user->ID,
        'login' => $user->user_login,
        'roles' => array_values($user->roles),
        'headers' => [
            'Cookie' => LOGGED_IN_COOKIE . '=' . $loggedIn . '; ' . AUTH_COOKIE . '=' . $auth,
            'X-WP-Nonce' => $restNonce,
        ],
        'ajax_nonce' => $ajaxNonce,
    ];
}

$out = [
    'site_url' => $siteUrl,
    'wp_version' => get_bloginfo('version'),
    'vuln_fixture_active' => $fixtureActive,
    'sample_posts' => [
        'public_id' => $publicPostId,
        'private_id' => $privatePostId,
        'draft_id' => $draftPostId,
    ],
    'identities' => [
        'anon' => ['user_id' => 0, 'login' => '', 'roles' => [], 'headers' => new stdClass()],
        'subscriber' => build_identity_headers($subscriber),
        'editor' => build_identity_headers($editor),
        'admin' => build_identity_headers($admin),
    ],
];

echo json_encode($out, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES) . "\n";
