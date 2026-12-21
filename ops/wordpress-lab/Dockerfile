FROM php:8.3-apache

RUN docker-php-ext-install mysqli opcache \
    && a2enmod rewrite headers

COPY apache-wp.conf /etc/apache2/conf-available/aegis-wp-lab.conf
COPY opcache.ini /usr/local/etc/php/conf.d/99-aegis-opcache.ini
RUN a2enconf aegis-wp-lab

WORKDIR /var/www/html
