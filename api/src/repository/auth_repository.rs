use std::env;

use anyhow::Result;
use mongodb::{bson::doc, Client, Collection};
extern crate dotenv;
use dotenv::dotenv;

use crate::models::auth_model::AuthModel;

pub struct AuthRepository {
    col: Collection<AuthModel>,
}

impl AuthRepository {
    pub async fn init() -> Self {
        dotenv().ok();
        let uri = match env::var("MONGO_URI") {
            Ok(v) => v.to_string(),
            Err(_) => panic!("Error loading env variable: 'MONGO_URI'"),
        };
        let database = match env::var("MONGO_DATABASE") {
            Ok(v) => v.to_string(),
            Err(_) => panic!("Error loading database env variable 'MONGO_DATABASE'"),
        };
        let client = Client::with_uri_str(uri)
            .await
            .expect("Error connecting to MongoDB");
        let db = client.database(&database);
        let col: Collection<AuthModel> = db.collection("Auth");
        Self { col }
    }

    pub async fn get_for_device(&self, device_id: String) -> Result<AuthModel> {
        let filter = doc! { "device_id": device_id };
        let auth = self.col.find_one(filter, None).await?;
        auth.ok_or_else(|| anyhow::anyhow!("Invalid device ID."))
    }
}
