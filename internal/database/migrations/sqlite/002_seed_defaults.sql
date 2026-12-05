-- 002_seed_defaults.sql (SQLite — Default popular genres and cast members)

INSERT OR IGNORE INTO genres (id, name, created_at, updated_at) VALUES
    ('01900000-0000-7000-8000-000000000001', 'Action',      strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000002', 'Adventure',   strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000003', 'Animation',   strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000004', 'Anime',       strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000005', 'Biography',   strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000006', 'Comedy',      strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000007', 'Crime',       strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000008', 'Documentary', strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000009', 'Drama',       strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000010', 'Family',      strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000011', 'Fantasy',     strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000012', 'Horror',      strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000013', 'Mystery',     strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000014', 'Romance',     strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000015', 'Sci-Fi',      strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000016', 'Thriller',    strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000017', 'War',         strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('01900000-0000-7000-8000-000000000018', 'Western',     strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now'));

WITH seed_cast(id, name, birth_date, nationality, gender) AS (
    VALUES
        ('01900000-0000-7000-8100-000000000001', 'Robert Pattinson',   '1986-05-13', 'British',          'male'),
        ('01900000-0000-7000-8100-000000000002', 'Timothée Chalamet',  '1995-12-27', 'American-French',  'male'),
        ('01900000-0000-7000-8100-000000000003', 'Zendaya Stoermer',   '1996-09-01', 'American',         'female'),
        ('01900000-0000-7000-8100-000000000004', 'Pedro Pascal',       '1975-04-02', 'Chilean-American', 'male'),
        ('01900000-0000-7000-8100-000000000005', 'Florence Pugh',      '1996-01-03', 'British',          'female'),
        ('01900000-0000-7000-8100-000000000006', 'Cillian Murphy',     '1976-05-25', 'Irish',            'male'),
        ('01900000-0000-7000-8100-000000000007', 'Margot Robbie',      '1990-07-02', 'Australian',       'female'),
        ('01900000-0000-7000-8100-000000000008', 'Ryan Gosling',       '1980-11-12', 'Canadian',         'male'),
        ('01900000-0000-7000-8100-000000000009', 'Emma Stone',         '1988-11-06', 'American',         'female'),
        ('01900000-0000-7000-8100-000000000010', 'Anya Taylor-Joy',    '1996-04-16', 'American-British', 'female'),
        ('01900000-0000-7000-8100-000000000011', 'Tom Holland',        '1996-06-01', 'British',          'male'),
        ('01900000-0000-7000-8100-000000000012', 'Scarlett Johansson', '1984-11-22', 'American',         'female'),
        ('01900000-0000-7000-8100-000000000013', 'Leonardo DiCaprio',  '1974-11-11', 'American',         'male'),
        ('01900000-0000-7000-8100-000000000014', 'Keanu Reeves',       '1964-09-02', 'Canadian',         'male'),
        ('01900000-0000-7000-8100-000000000015', 'Robert Downey Jr.',  '1965-04-04', 'American',         'male'),
        ('01900000-0000-7000-8100-000000000016', 'Ana de Armas',       '1988-04-30', 'Cuban-Spanish',    'female'),
        ('01900000-0000-7000-8100-000000000017', 'Jenna Ortega',       '2002-09-27', 'American',         'female'),
        ('01900000-0000-7000-8100-000000000018', 'Austin Butler',      '1991-08-17', 'American',         'male'),
        ('01900000-0000-7000-8100-000000000019', 'Sydney Sweeney',     '1997-09-12', 'American',         'female'),
        ('01900000-0000-7000-8100-000000000020', 'Tom Cruise',         '1962-07-03', 'American',         'male'),
        ('01900000-0000-7000-8100-000000000021', 'Brad Pitt',          '1963-12-18', 'American',         'male'),
        ('01900000-0000-7000-8100-000000000022', 'Denzel Washington',  '1954-12-28', 'American',         'male'),
        ('01900000-0000-7000-8100-000000000023', 'Rebecca Ferguson',   '1983-10-19', 'Swedish',          'female'),
        ('01900000-0000-7000-8100-000000000024', 'Glen Powell',        '1988-10-21', 'American',         'male'),
        ('01900000-0000-7000-8100-000000000025', 'Henry Cavill',       '1983-05-05', 'British',          'male')
)
INSERT OR IGNORE INTO cast_members (id, name, birth_date, nationality, gender, created_at, updated_at)
SELECT s.id, s.name, s.birth_date, s.nationality, s.gender,
       strftime('%Y-%m-%dT%H:%M:%SZ', 'now'),
       strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
FROM seed_cast s
WHERE NOT EXISTS (
    SELECT 1 FROM cast_members cm WHERE LOWER(cm.name) = LOWER(s.name)
);

WITH seed_users(id, username, email, password_hash, role, privileges) AS (
    VALUES ('01900000-0000-7000-8200-000000000001', 'floxflix', 'hello@floxflix.io', '$2a$10$ITlTigClbukf6e0TugmBueVB0USHCVdA9z5bM9kRsD5ORQ3nJOSWO', 'admin', '["read","write","update","delete","manage"]')
)
INSERT OR IGNORE INTO users (id, username, email, password_hash, avatar, role, privileges, profile, created_at, updated_at)
SELECT s.id, s.username, s.email, s.password_hash, NULL, s.role, s.privileges, NULL, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
FROM seed_users s
WHERE NOT EXISTS (
    SELECT 1 FROM users WHERE LOWER(users.email) = LOWER(s.email)
);

INSERT OR IGNORE INTO viewers (id, user_id, name, color, pin_hash, max_maturity_rating, preferred_audio_lang, preferred_subtitle_lang, created_at, updated_at) VALUES 
('01900000-0000-7000-8300-000000000001', '01900000-0000-7000-8200-000000000001', 'User', '#1890ff', NULL, NULL, NULL, NULL, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
